package registration

import (
	"context"
	"reflect"
	"strings"
	"testing"

	"github.com/cohesity/go-sdk/v2/models"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func ptr[T any](v T) *T { return &v }

// TestVMwareParams_updateKeepsUnmanagedSettings checks that an update sends back the vCenter
// settings this resource does not manage, and replaces the ones it does.
func TestVMwareParams_updateKeepsUnmanagedSettings(t *testing.T) {
	current := &models.VmwareSourceRegistrationParams{
		Type: ptr("kVCenter"),
		VCenterParams: &models.VcenterRegistrationParams{
			CaCert:                           ptr("old-ca"),
			LinkVmsAcrossVcenter:             ptr(true),
			MinFreeDatastoreSpaceForBackupGb: ptr(int64(50)),
			ThrottlingParams: &models.VmwareThrottlingParams{
				MaxConcurrentBackups:         ptr(int32(3)),
				MaxConcurrentStreams:         ptr(int32(9)),
				NewTaskLatencyThresholdMsecs: ptr(int64(1)),
			},
		},
	}
	current.VCenterParams.Description = ptr("set in the UI")
	current.VCenterParams.Endpoint = ptr("old.example.com")

	m := model(VMwareTypeVCenter)
	m.EnableLatencyThrottling = types.BoolValue(false)
	vc := build(t, m, current).VCenterParams

	if vc.LinkVmsAcrossVcenter == nil || !*vc.LinkVmsAcrossVcenter || vc.MinFreeDatastoreSpaceForBackupGb == nil ||
		*vc.MinFreeDatastoreSpaceForBackupGb != 50 || vc.Description == nil || *vc.Description != "set in the UI" {
		t.Errorf("unmanaged vCenter settings not kept: %+v", vc)
	}
	if *vc.Endpoint != "vc.example.com" || *vc.Password != "secret" || vc.CaCert != nil {
		t.Errorf("managed settings not applied: endpoint %q, caCert %v", *vc.Endpoint, vc.CaCert)
	}
	th := vc.ThrottlingParams
	if th == nil || *th.MaxConcurrentBackups != 3 || *th.MaxConcurrentStreams != 5 ||
		th.NewTaskLatencyThresholdMsecs != nil || th.ActiveTaskLatencyThresholdMsecs != nil {
		t.Errorf("throttling = %+v, want maxConcurrentBackups kept, streams 5, no latency limits", th)
	}
	if *current.VCenterParams.Endpoint != "old.example.com" || *current.VCenterParams.ThrottlingParams.MaxConcurrentStreams != 9 {
		t.Error("vmwareParams modified current")
	}
}

// model returns a model of the given vmware_type with stream and latency throttling on.
func model(vmwareType string) RegistrationVMwareModel {
	return RegistrationVMwareModel{
		Endpoint:                types.StringValue("vc.example.com"),
		VMwareType:              types.StringValue(vmwareType),
		Username:                types.StringValue("admin"),
		Password:                types.StringValue("secret"),
		EnableSSLVerification:   types.BoolValue(false),
		CACertificate:           types.StringNull(),
		CapStreamsPerDatastore:  types.BoolValue(true),
		NumberOfStreams:         types.Int64Value(5),
		EnableLatencyThrottling: types.BoolValue(true),
		NewTaskLatency:          types.Int64Value(110),
		ActiveTaskLatency:       types.Int64Value(120),
		VCenterCredentials:      types.ListNull(vcenterCredentialType),
	}
}

// build calls vmwareParams and fails the test on error diagnostics.
func build(t *testing.T, m RegistrationVMwareModel, current *models.VmwareSourceRegistrationParams) *models.VmwareSourceRegistrationParams {
	t.Helper()
	p, diags := m.vmwareParams(context.Background(), current)
	if diags.HasError() {
		t.Fatalf("vmwareParams: %v", diags)
	}
	return p
}

// TestVMwareParams_vCenter checks the vCenter request: endpoint, credentials, no CA certificate
// while verification is off, and all throttling limits.
func TestVMwareParams_vCenter(t *testing.T) {
	p := build(t, model(VMwareTypeVCenter), nil)
	if *p.Type != "kVCenter" || p.VCenterParams == nil || p.EsxiParams != nil {
		t.Fatalf("type %q, vCenterParams %v, esxiParams %v", *p.Type, p.VCenterParams, p.EsxiParams)
	}
	vc := p.VCenterParams
	if *vc.Endpoint != "vc.example.com" || *vc.Username != "admin" || *vc.Password != "secret" {
		t.Errorf("endpoint/credentials = %q %q %q", *vc.Endpoint, *vc.Username, *vc.Password)
	}
	if vc.CaCert != nil {
		t.Error("caCert sent while enable_ssl_verification is false")
	}
	th := vc.ThrottlingParams
	if th == nil || *th.MaxConcurrentStreams != 5 || *th.NewTaskLatencyThresholdMsecs != 110 || *th.ActiveTaskLatencyThresholdMsecs != 120 {
		t.Errorf("throttling = %+v", th)
	}
}

// TestVMwareParams_throttlingOff checks that no throttling parameters are sent while both
// toggles are off.
func TestVMwareParams_throttlingOff(t *testing.T) {
	m := model(VMwareTypeVCenter)
	m.CapStreamsPerDatastore = types.BoolValue(false)
	m.EnableLatencyThrottling = types.BoolValue(false)
	if th := build(t, m, nil).VCenterParams.ThrottlingParams; th != nil {
		t.Errorf("throttling = %+v, want nil", th)
	}
}

// TestVMwareParams_standaloneHost checks that HostSystem is sent as a standalone ESXi
// registration with its stream limit.
func TestVMwareParams_standaloneHost(t *testing.T) {
	m := model(VMwareTypeHostSystem)
	m.EnableLatencyThrottling = types.BoolValue(false)
	p := build(t, m, nil)
	if *p.Type != "kStandaloneHost" || p.EsxiParams == nil || p.VCenterParams != nil {
		t.Fatalf("type %q, esxiParams %v, vCenterParams %v", *p.Type, p.EsxiParams, p.VCenterParams)
	}
	if *p.EsxiParams.MaxConcurrentStreams != 5 {
		t.Errorf("maxConcurrentStreams = %d, want 5", *p.EsxiParams.MaxConcurrentStreams)
	}
}

// TestVMwareParams_passwordFromEnvironment checks that the password falls back to
// COHESITY_REGISTRATION_VMWARE_PASSWORD.
func TestVMwareParams_passwordFromEnvironment(t *testing.T) {
	t.Setenv(EnvPassword, "from-env")
	m := model(VMwareTypeVCenter)
	m.Password = types.StringNull()
	if got := *build(t, m, nil).VCenterParams.Password; got != "from-env" {
		t.Errorf("password = %q, want the value of %s", got, EnvPassword)
	}
}

// TestVMwareParams_vCloudDirector checks that VCloudDirector is sent as a vCloud Director
// registration carrying the credentials of each vCenter.
func TestVMwareParams_vCloudDirector(t *testing.T) {
	m := model(VMwareTypeVCloudDirector)
	m.CapStreamsPerDatastore = types.BoolValue(false)
	m.EnableLatencyThrottling = types.BoolValue(false)
	creds, diags := types.ListValueFrom(context.Background(), vcenterCredentialType, []VCenterCredentialModel{{
		Endpoint: types.StringValue("vc1.example.com"),
		Username: types.StringValue("vc-admin"),
		Password: types.StringValue("vc-secret"),
	}})
	if diags.HasError() {
		t.Fatal(diags)
	}
	m.VCenterCredentials = creds

	p := build(t, m, nil)
	if *p.Type != "kvCloudDirector" || p.VcdParams == nil || p.VCenterParams != nil {
		t.Fatalf("type %q, vcdParams %v, vCenterParams %v", *p.Type, p.VcdParams, p.VCenterParams)
	}
	if *p.VcdParams.Endpoint != "vc.example.com" || *p.VcdParams.Password != "secret" {
		t.Errorf("vCloud Director endpoint/password = %q %q", *p.VcdParams.Endpoint, *p.VcdParams.Password)
	}
	list := p.VcdParams.VcenterCredentialInfoList
	if len(list) != 1 || *list[0].Endpoint != "vc1.example.com" ||
		*list[0].Username != "vc-admin" || *list[0].Password != "vc-secret" {
		t.Errorf("vcenterCredentialInfoList = %+v", list)
	}
}

// TestApplyRegistration_username checks that a vCloud Director username the cluster stores with
// its @SYSTEM organization is not reported as drift, while a different user is.
func TestApplyRegistration_username(t *testing.T) {
	for name, tc := range map[string]struct {
		params           *models.VmwareSourceRegistrationParams
		configured, want string
	}{
		"vCloud Director system user": {
			params:     &models.VmwareSourceRegistrationParams{VcdParams: &models.VcdRegistrationParams{}},
			configured: "administrator", want: "administrator",
		},
		"vCloud Director other user": {
			params:     &models.VmwareSourceRegistrationParams{VcdParams: &models.VcdRegistrationParams{}},
			configured: "operator", want: "administrator@SYSTEM",
		},
		"vCenter keeps @SYSTEM as a different user": {
			params:     &models.VmwareSourceRegistrationParams{VCenterParams: &models.VcenterRegistrationParams{}},
			configured: "administrator", want: "administrator@SYSTEM",
		},
	} {
		t.Run(name, func(t *testing.T) {
			if tc.params.VcdParams != nil {
				tc.params.VcdParams.Username = ptr("administrator@SYSTEM")
			} else {
				tc.params.VCenterParams.Username = ptr("administrator@SYSTEM")
			}
			m := model(VMwareTypeVCloudDirector)
			m.Username = types.StringValue(tc.configured)
			m.applyRegistration(tc.params)
			if got := m.Username.ValueString(); got != tc.want {
				t.Errorf("username = %q, want %q", got, tc.want)
			}
		})
	}
}

// TestApplyRegistration_import checks that after an import, when only id is in state, the
// toggles are set from the limits the cluster reports and unreported limits take their defaults.
func TestApplyRegistration_import(t *testing.T) {
	imported := func() RegistrationVMwareModel {
		return RegistrationVMwareModel{
			VCenterCredentials: types.ListNull(vcenterCredentialType),
		}
	}

	vc := &models.VmwareSourceRegistrationParams{Type: ptr("kVCenter"), VCenterParams: &models.VcenterRegistrationParams{
		ThrottlingParams: &models.VmwareThrottlingParams{
			MaxConcurrentStreams:            ptr(int32(5)),
			NewTaskLatencyThresholdMsecs:    ptr(int64(110)),
			ActiveTaskLatencyThresholdMsecs: ptr(int64(120)),
		},
	}}
	m := imported()
	m.applyRegistration(vc)
	if m.VMwareType.ValueString() != VMwareTypeVCenter || !m.CapStreamsPerDatastore.ValueBool() || m.NumberOfStreams.ValueInt64() != 5 ||
		!m.EnableLatencyThrottling.ValueBool() || m.NewTaskLatency.ValueInt64() != 110 || m.ActiveTaskLatency.ValueInt64() != 120 ||
		m.EnableSSLVerification.IsNull() || m.EnableSSLVerification.ValueBool() {
		t.Errorf("imported vCenter = %+v", m)
	}

	m = imported()
	m.applyRegistration(&models.VmwareSourceRegistrationParams{Type: ptr("kvCloudDirector"), VcdParams: &models.VcdRegistrationParams{}})
	if m.CapStreamsPerDatastore.ValueBool() || m.EnableLatencyThrottling.ValueBool() || m.EnableSSLVerification.ValueBool() ||
		m.NumberOfStreams.ValueInt64() != defaultNumberOfStreams || m.NewTaskLatency.ValueInt64() != defaultTaskLatency ||
		m.ActiveTaskLatency.ValueInt64() != defaultTaskLatency {
		t.Errorf("imported vCloud Director = %+v, want toggles off and default limits", m)
	}
}

// TestPasswordFromEnvironment checks that an unset password is planned from
// COHESITY_REGISTRATION_VMWARE_PASSWORD, and that a configured password is kept.
func TestPasswordFromEnvironment(t *testing.T) {
	plan := func(config types.String) types.String {
		req := planmodifier.StringRequest{ConfigValue: config, PlanValue: types.StringUnknown()}
		resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
		passwordFromEnvironment{}.PlanModifyString(context.Background(), req, resp)
		return resp.PlanValue
	}

	t.Setenv(EnvPassword, "from-env")
	if got := plan(types.StringNull()); got.ValueString() != "from-env" {
		t.Errorf("unset password planned as %v, want the environment value", got)
	}
	if got := plan(types.StringValue("configured")); !got.IsUnknown() {
		t.Errorf("configured password changed to %v", got)
	}
	t.Setenv(EnvPassword, "")
	if got := plan(types.StringNull()); !got.IsNull() {
		t.Errorf("unset password without environment value planned as %v, want null", got)
	}
}

// validate runs ValidateConfig on a configuration with the given attributes set and all others
// null, and returns the summaries of the error diagnostics.
func validate(t *testing.T, attrs map[string]tftypes.Value) []string {
	t.Helper()
	ctx := context.Background()
	r := &registrationVMwareResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)

	objType := schemaResp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	values := make(map[string]tftypes.Value, len(objType.AttributeTypes))
	for name, typ := range objType.AttributeTypes {
		values[name] = tftypes.NewValue(typ, nil)
	}
	for name, v := range attrs {
		values[name] = v
	}

	var resp resource.ValidateConfigResponse
	r.ValidateConfig(ctx, resource.ValidateConfigRequest{
		Config: tfsdk.Config{Schema: schemaResp.Schema, Raw: tftypes.NewValue(objType, values)},
	}, &resp)
	var errs []string
	for _, d := range resp.Diagnostics.Errors() {
		errs = append(errs, d.Summary())
	}
	return errs
}

// credentials returns a vcenter_credentials value with one vCenter.
func credentials() tftypes.Value {
	objType := tftypes.Object{AttributeTypes: map[string]tftypes.Type{
		RegistrationVMwareFieldEndpoint: tftypes.String,
		RegistrationVMwareFieldUsername: tftypes.String,
		RegistrationVMwareFieldPassword: tftypes.String,
	}}
	return tftypes.NewValue(tftypes.List{ElementType: objType}, []tftypes.Value{
		tftypes.NewValue(objType, map[string]tftypes.Value{
			RegistrationVMwareFieldEndpoint: tftypes.NewValue(tftypes.String, "vc1.example.com"),
			RegistrationVMwareFieldUsername: tftypes.NewValue(tftypes.String, "admin"),
			RegistrationVMwareFieldPassword: tftypes.NewValue(tftypes.String, "secret"),
		}),
	})
}

// TestValidateConfig_vCenterCredentials checks that vcenter_credentials is required for
// VCloudDirector and rejected for the other VMware types.
func TestValidateConfig_vCenterCredentials(t *testing.T) {
	base := map[string]tftypes.Value{
		RegistrationVMwareFieldEndpoint: tftypes.NewValue(tftypes.String, "vcd.example.com"),
		RegistrationVMwareFieldUsername: tftypes.NewValue(tftypes.String, "admin"),
		RegistrationVMwareFieldPassword: tftypes.NewValue(tftypes.String, "secret"),
	}
	with := func(extra map[string]tftypes.Value) map[string]tftypes.Value {
		out := map[string]tftypes.Value{}
		for k, v := range base {
			out[k] = v
		}
		for k, v := range extra {
			out[k] = v
		}
		return out
	}
	vcd := tftypes.NewValue(tftypes.String, VMwareTypeVCloudDirector)

	for name, tc := range map[string]struct {
		attrs map[string]tftypes.Value
		want  string
	}{
		"vCloud Director without credentials": {
			attrs: with(map[string]tftypes.Value{RegistrationVMwareFieldVMwareType: vcd}),
			want:  RegistrationVMwareErrMissingVCenterCreds,
		},
		"vCloud Director with credentials": {
			attrs: with(map[string]tftypes.Value{
				RegistrationVMwareFieldVMwareType:         vcd,
				RegistrationVMwareFieldVCenterCredentials: credentials(),
			}),
		},
		"vCenter (default type) with credentials": {
			attrs: with(map[string]tftypes.Value{RegistrationVMwareFieldVCenterCredentials: credentials()}),
			want:  RegistrationVMwareErrUnsupportedVCenterCreds,
		},
		"vCenter without credentials": {
			attrs: base,
		},
	} {
		t.Run(name, func(t *testing.T) {
			errs := strings.Join(validate(t, tc.attrs), "; ")
			if tc.want == "" && errs != "" {
				t.Errorf("unexpected errors: %s", errs)
			}
			if tc.want != "" && !strings.Contains(errs, tc.want) {
				t.Errorf("errors = %q, want %q", errs, tc.want)
			}
		})
	}
}

// legacyState is cohesity_source_vmware state written by the SDKv2 provider (v2.1.4).
const legacyState = `{
  "id": "42",
  "endpoint": "vc.example.com",
  "vmware_type": "VCenter",
  "username": "admin",
  "password": "secret",
  "enable_ssl_verification": false,
  "ca_certificate": "",
  "cap_streams_per_datastore": true,
  "number_of_streams": 5,
  "enable_latency_throttling": true,
  "new_task_latency": 110,
  "active_task_latency": 120
}`

// moveState runs the state movers of cohesity_registration_vmware on cohesity_source_vmware
// state from the provider at providerAddress.
func moveState(t *testing.T, providerAddress, sourceState string) *resource.MoveStateResponse {
	t.Helper()
	ctx := context.Background()
	r := &registrationVMwareResource{}
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	resp := &resource.MoveStateResponse{TargetState: tfsdk.State{
		Schema: schemaResp.Schema,
		Raw:    tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil),
	}}
	for _, mover := range r.MoveState(ctx) {
		mover.StateMover(ctx, resource.MoveStateRequest{
			SourceProviderAddress: providerAddress,
			SourceTypeName:        LegacyResourceSourceVMware,
			SourceRawState:        &tfprotov6.RawState{JSON: []byte(sourceState)},
		}, resp)
	}
	return resp
}

// TestMoveResourceState_fromSourceVMware checks that every attribute of SDKv2 state is carried
// over and that the empty legacy ca_certificate becomes null.
func TestMoveResourceState_fromSourceVMware(t *testing.T) {
	resp := moveState(t, "registry.terraform.io/cohesity/cohesity", legacyState)
	if resp.Diagnostics.HasError() {
		t.Fatalf("diagnostics: %v", resp.Diagnostics)
	}
	var got RegistrationVMwareModel
	if diags := resp.TargetState.Get(context.Background(), &got); diags.HasError() {
		t.Fatalf("reading moved state: %v", diags)
	}

	want := RegistrationVMwareModel{
		ID:                      types.StringValue("42"),
		Endpoint:                types.StringValue("vc.example.com"),
		VMwareType:              types.StringValue(VMwareTypeVCenter),
		Username:                types.StringValue("admin"),
		Password:                types.StringValue("secret"),
		EnableSSLVerification:   types.BoolValue(false),
		CACertificate:           types.StringNull(),
		CapStreamsPerDatastore:  types.BoolValue(true),
		NumberOfStreams:         types.Int64Value(5),
		EnableLatencyThrottling: types.BoolValue(true),
		NewTaskLatency:          types.Int64Value(110),
		ActiveTaskLatency:       types.Int64Value(120),
		VCenterCredentials:      types.ListNull(vcenterCredentialType),
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("moved state = %+v, want %+v", got, want)
	}
}

// TestMoveResourceState_rejectsOtherProviders checks that a same-named type from another
// provider is not moved; the framework reports a move that no mover handles as unsupported.
func TestMoveResourceState_rejectsOtherProviders(t *testing.T) {
	resp := moveState(t, "registry.terraform.io/hashicorp/random", legacyState)
	if resp.Diagnostics.HasError() || !resp.TargetState.Raw.IsNull() {
		t.Fatal("state from another provider was moved")
	}
}

// TestMoveResourceState_rejectsNonNumericID checks that the move fails when id is not a v1
// protection source ID.
func TestMoveResourceState_rejectsNonNumericID(t *testing.T) {
	resp := moveState(t, "registry.terraform.io/cohesity/cohesity", `{"id": "abc", "endpoint": "vc.example.com"}`)
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error for a non-numeric source ID")
	}
}

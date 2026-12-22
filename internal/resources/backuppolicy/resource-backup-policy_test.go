package backuppolicy

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/cohesity/go-sdk/v2/models"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/provider"
	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
)

// legacyState is the state v2.1.4 wrote for legacyConfig, taken from terraform.tfstate. The
// API was a stub that returned what it was sent, so a real cluster may fill in more fields.
const legacyState = `{
  "backup_policy": [{
    "bmr": [{"retention": [{"data_lock_config": [], "duration": 1, "unit": "Months"}], "schedule": [{"day_schedule": [], "month_schedule": [{"day_of_month": 0, "day_of_week": ["Sunday"], "week_of_month": "First"}], "unit": "Months", "week_schedule": [], "year_schedule": []}]}],
    "cdp": [{"retention": [{"data_lock_config": [], "duration": 4, "unit": "Hours"}]}],
    "log": [{"retention": [{"data_lock_config": [], "duration": 3, "unit": "Days"}], "schedule": [{"hour_schedule": [{"frequency": 1}], "minute_schedule": [], "unit": "Hours"}]}],
    "regular": [{"full": [{"day_schedule": [], "month_schedule": [{"day_of_month": 18, "day_of_week": null, "week_of_month": ""}], "unit": "Months", "week_schedule": [], "year_schedule": []}], "full_backups": [], "incremental": [{"day_schedule": [], "hour_schedule": [], "minute_schedule": [], "month_schedule": [], "unit": "Weeks", "week_schedule": [{"day_of_week": ["Monday", "Friday"]}], "year_schedule": []}], "retention": [{"data_lock_config": [{"duration": 2, "enable_worm_on_external_target": false, "mode": "Compliance", "unit": "Days"}], "duration": 1, "unit": "Weeks"}]}],
    "run_timeouts": [{"backup_type": "kFull", "timeout_minutes": 0}, {"backup_type": "kLog", "timeout_minutes": 60}],
    "storage_array_snapshot": [{"retention": [{"data_lock_config": [], "duration": 1, "unit": "Years"}], "schedule": [{"day_schedule": [], "hour_schedule": [], "minute_schedule": [], "month_schedule": [], "unit": "Years", "week_schedule": [], "year_schedule": [{"day_of_year": "Last"}]}]}]
  }],
  "data_lock": "",
  "description": "Gold policy",
  "enable_smart_local_retention_adjustment": false,
  "id": "1:2:3",
  "is_cbs_enabled": false,
  "last_modification_time_usecs": 1700000000000001,
  "name": "gold",
  "retry_options": [{"retries": 3, "retry_interval_mins": 5}],
  "skip_interval_mins": 0,
  "version": 1
}`

const legacyConfig = `{
  "name": "gold",
  "description": "Gold policy",
  "retry_options": [{}],
  "backup_policy": [{
    "regular": [{
      "incremental": [{"unit": "Weeks", "week_schedule": [{"day_of_week": ["Monday", "Friday"]}]}],
      "full": [{"unit": "Months", "month_schedule": [{"day_of_month": 18}]}],
      "retention": [{"unit": "Weeks", "duration": 1, "data_lock_config": [{"mode": "Compliance", "unit": "Days", "duration": 2}]}]
    }],
    "log": [{"schedule": [{"unit": "Hours", "hour_schedule": [{"frequency": 1}]}], "retention": [{"unit": "Days", "duration": 3}]}],
    "bmr": [{
      "schedule": [{"unit": "Months", "month_schedule": [{"day_of_week": ["Sunday"], "week_of_month": "First"}]}],
      "retention": [{"unit": "Months", "duration": 1}]
    }],
    "cdp": [{"retention": [{"unit": "Hours", "duration": 4}]}],
    "storage_array_snapshot": [{
      "schedule": [{"unit": "Years", "year_schedule": [{"day_of_year": "Last"}]}],
      "retention": [{"unit": "Years", "duration": 1}]
    }],
    "run_timeouts": [{"backup_type": "kFull"}, {"timeout_minutes": 60, "backup_type": "kLog"}]
  }]
}`

// Parts of the regular block.
const (
	incremental    = `"incremental": [{"unit": "Days", "day_schedule": [{"frequency": 1}]}]`
	weekly         = `[{"unit": "Weeks", "week_schedule": [{"day_of_week": ["Sunday"]}]}]`
	fullBackups    = `"full_backups": [{"schedule": ` + weekly + `, "retention": [{"unit": "Months", "duration": 3}]}]`
	archivalTarget = `"primary_backup_target": {"target_type": "Archival", "archival_target_settings": {"target_id": 1491}}`
)

const minimalConfig = `{"name": "gold", "backup_policy": [{"regular": [{"retention": [{"unit": "Weeks", "duration": 1}]}]}]}`

// The real provider cannot be used here, because it imports this package.
type testProvider struct{ client *client.Client }

func (testProvider) Metadata(_ context.Context, _ provider.MetadataRequest, resp *provider.MetadataResponse) {
	resp.TypeName = "cohesity"
}
func (testProvider) Schema(context.Context, provider.SchemaRequest, *provider.SchemaResponse) {}
func (p testProvider) Configure(_ context.Context, _ provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	resp.ResourceData = p.client
}
func (testProvider) DataSources(context.Context) []func() datasource.DataSource { return nil }
func (testProvider) Resources(context.Context) []func() resource.Resource {
	return []func() resource.Resource{NewResource}
}

type server struct {
	tfprotov6.ProviderServer
	t   *testing.T
	typ tftypes.Object
}

func newServer(t *testing.T) server {
	t.Helper()
	return newServerWithClient(t, nil)
}

func newServerWithClient(t *testing.T, c *client.Client) server {
	t.Helper()
	srv, err := providerserver.NewProtocol6WithError(testProvider{c})()
	if err != nil {
		t.Fatal(err)
	}
	return server{srv, t, policySchema().Type().TerraformType(context.Background()).(tftypes.Object)}
}

func (s server) value(jsonValue string) tftypes.Value {
	s.t.Helper()
	v, err := (tfprotov6.RawState{JSON: []byte(jsonValue)}).Unmarshal(s.typ)
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

func (s server) dynamic(v tftypes.Value) *tfprotov6.DynamicValue {
	s.t.Helper()
	d, err := tfprotov6.NewDynamicValue(s.typ, v)
	if err != nil {
		s.t.Fatal(err)
	}
	return &d
}

func (s server) upgrade(state string) tftypes.Value {
	s.t.Helper()
	resp, err := s.UpgradeResourceState(context.Background(), &tfprotov6.UpgradeResourceStateRequest{
		TypeName: "cohesity_" + ResourceCohesityBackupPolicy,
		Version:  0,
		RawState: &tfprotov6.RawState{JSON: []byte(state)},
	})
	if err != nil {
		s.t.Fatal(err)
	}
	s.noErrors(resp.Diagnostics)
	v, err := resp.UpgradedState.Unmarshal(s.typ)
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

func (s server) plan(prior, config tftypes.Value) tftypes.Value {
	s.t.Helper()
	resp, err := s.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "cohesity_" + ResourceCohesityBackupPolicy,
		PriorState:       s.dynamic(prior),
		ProposedNewState: s.dynamic(proposed(s.t, prior, config)),
		Config:           s.dynamic(config),
	})
	if err != nil {
		s.t.Fatal(err)
	}
	s.noErrors(resp.Diagnostics)
	if len(resp.RequiresReplace) > 0 {
		s.t.Errorf("replacement planned for %v", resp.RequiresReplace)
	}
	v, err := resp.PlannedState.Unmarshal(s.typ)
	if err != nil {
		s.t.Fatal(err)
	}
	return v
}

func (s server) noErrors(diags []*tfprotov6.Diagnostic) {
	s.t.Helper()
	for _, d := range diags {
		s.t.Fatalf("diagnostic: %s: %s (%s)", d.Summary, d.Detail, d.Attribute)
	}
}

// proposed builds ProposedNewState the way Terraform does: the configuration, with prior
// values for attributes that are not configured. All of those are Computed in this schema.
func proposed(t *testing.T, prior, config tftypes.Value) tftypes.Value {
	t.Helper()
	if !config.IsKnown() {
		return config
	}
	isBlock := false
	if l, ok := config.Type().(tftypes.List); ok {
		isBlock = l.ElementType.Is(tftypes.Object{})
	}
	switch {
	case config.IsNull() && !isBlock:
		// Terraform does not carry over an object in which an attribute is set that is
		// Optional but not Computed, such as archival_target_settings.
		if config.Type().Is(tftypes.Object{}) && !prior.IsNull() {
			var was map[string]tftypes.Value
			must(t, prior.As(&was))
			if settings, ok := was[BackupPolicyFieldArchivalTargetSettings]; ok && !settings.IsNull() {
				return config
			}
		}
		return prior
	case config.Type().Is(tftypes.Object{}):
		var attrs, was map[string]tftypes.Value
		must(t, config.As(&attrs))
		if !prior.IsNull() {
			must(t, prior.As(&was))
		}
		merged := make(map[string]tftypes.Value, len(attrs)) // As shares its map with config
		for k, v := range attrs {
			p, ok := was[k]
			if !ok {
				p = tftypes.NewValue(v.Type(), nil)
			}
			merged[k] = proposed(t, p, v)
		}
		return tftypes.NewValue(config.Type(), merged)
	case isBlock:
		var elems, was []tftypes.Value
		must(t, config.As(&elems))
		must(t, prior.As(&was))
		merged := make([]tftypes.Value, len(elems))
		for i, v := range elems {
			p := tftypes.NewValue(v.Type(), nil)
			if i < len(was) {
				p = was[i]
			}
			merged[i] = proposed(t, p, v)
		}
		return tftypes.NewValue(config.Type(), merged)
	}
	return config
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func model(t *testing.T, v tftypes.Value) BackupPolicyModel {
	t.Helper()
	var m BackupPolicyModel
	state := tfsdk.State{Raw: v, Schema: policySchema()}
	if diags := state.Get(context.Background(), &m); diags.HasError() {
		t.Fatal(diags)
	}
	return m
}

// edit applies string replacements to a JSON document, failing on one that has no effect.
func edit(t *testing.T, doc string, oldnew ...string) string {
	t.Helper()
	for i := 0; i < len(oldnew); i += 2 {
		if !strings.Contains(doc, oldnew[i]) {
			t.Fatalf("%q not found", oldnew[i])
		}
		doc = strings.Replace(doc, oldnew[i], oldnew[i+1], 1)
	}
	if !json.Valid([]byte(doc)) {
		t.Fatalf("invalid JSON: %s", doc)
	}
	return doc
}

func TestSchema_implementation(t *testing.T) {
	if diags := policySchema().ValidateImplementation(context.Background()); diags.HasError() {
		t.Fatal(diags)
	}
	if v := policySchema().Version; v != 0 {
		t.Errorf("schema version = %d, want 0 so that v2.1.4 can still read the state", v)
	}
}

func TestUpgradeResourceState_fromSDKv2(t *testing.T) {
	s := newServer(t)
	if got, want := s.upgrade(legacyState), s.value(legacyState); !got.Equal(want) {
		diff, _ := got.Diff(want)
		t.Errorf("state changed: %v", diff)
	}
}

func TestPlan_upgradeFromSDKv2IsEmpty(t *testing.T) {
	const version = `"version": 1`
	for name, tt := range map[string]struct{ state, config []string }{
		"version 1":            {},
		"version 0":            {state: []string{version, `"version": 0`}}, // stored on Cohesity 7.3 and later
		"version 1 configured": {config: []string{`"name": "gold"`, `"name": "gold", ` + version}},
	} {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			prior := s.upgrade(edit(t, legacyState, tt.state...))
			planned := s.plan(prior, s.value(edit(t, legacyConfig, tt.config...)))
			if !planned.Equal(prior) {
				diff, _ := planned.Diff(prior)
				t.Errorf("changes planned: %v", diff)
			}
		})
	}
}

// Most policies on a real cluster have no version. With a default of 1, importing one
// planned a change that the cluster then rejected.
func TestPlan_importedVersionIsEmpty(t *testing.T) {
	for name, tt := range map[string]struct {
		field string
		want  types.Int64
	}{
		"absent": {``, num(0)},
		"0":      {`"version": 0,`, num(0)},
		"1":      {`"version": 1,`, num(1)},
	} {
		t.Run(name, func(t *testing.T) {
			imported := flattenJSON(t, BackupPolicyModel{ID: str("1:2:3")}, `{"name": "gold", `+tt.field+` "lastModificationTimeUsecs": 7,
				"backupPolicy": {"regular": {"retention": {"unit": "Weeks", "duration": 1}}}}`)
			s := newServer(t)
			state := tfsdk.State{Schema: policySchema(), Raw: tftypes.NewValue(s.typ, nil)}
			if diags := state.Set(context.Background(), &imported); diags.HasError() {
				t.Fatal(diags)
			}
			got := model(t, s.plan(state.Raw, s.value(minimalConfig)))
			if imported.Version != tt.want || got.Version != tt.want {
				t.Errorf("version: imported %s, planned %s, want %s", imported.Version, got.Version, tt.want)
			}
			// Any planned change makes this unknown.
			if got.LastModificationTimeUsecs != num(7) {
				t.Errorf("last_modification_time_usecs = %s, want no change planned", got.LastModificationTimeUsecs)
			}
		})
	}
}

func TestPlan_create(t *testing.T) {
	s := newServer(t)
	m := model(t, s.plan(tftypes.NewValue(s.typ, nil), s.value(legacyConfig)))

	if !m.ID.IsUnknown() || !m.LastModificationTimeUsecs.IsUnknown() || !m.Version.IsUnknown() {
		t.Errorf("id = %s, last_modification_time_usecs = %s, version = %s, want unknown", m.ID, m.LastModificationTimeUsecs, m.Version)
	}
	if m.RetryOptions[0].Retries != num(3) || m.RetryOptions[0].RetryIntervalMins != num(5) {
		t.Errorf("retry_options = %v, want defaults 3, 5", m.RetryOptions)
	}
	if target := m.BackupPolicy[0].Regular[0].PrimaryBackupTarget; !target.IsUnknown() {
		t.Errorf("primary_backup_target = %s, want unknown because the cluster may choose it", target)
	}
	month := m.BackupPolicy[0].Regular[0].Full[0].MonthSchedule[0]
	lock := m.BackupPolicy[0].Regular[0].Retention[0].DataLockConfig[0]
	for name, v := range map[string]interface{ IsNull() bool }{
		"data_lock":          m.DataLock,
		"is_cbs_enabled":     m.IsCBSEnabled,
		"skip_interval_mins": m.SkipIntervalMins,
		"enable_smart_local_retention_adjustment": m.EnableSmartLocalRetentionAdjustment,
		"day_of_week":                    month.DayOfWeek,
		"week_of_month":                  month.WeekOfMonth,
		"enable_worm_on_external_target": lock.EnableWormOnExternalTarget,
		"timeout_minutes":                m.BackupPolicy[0].RunTimeouts[0].TimeoutMinutes,
	} {
		if !v.IsNull() {
			t.Errorf("%s = %v, want null", name, v)
		}
	}
}

func TestPlan_update(t *testing.T) {
	const month = `"month_schedule": [{"day_of_week": ["Sunday"], "week_of_month": "First"}]`
	tests := map[string]struct {
		state, config []string // edits to legacyState and legacyConfig
		check         func(BackupPolicyModel) bool
	}{
		"change a nested value": {
			config: []string{`"unit": "Weeks", "duration": 1`, `"unit": "Weeks", "duration": 2`},
			check: func(m BackupPolicyModel) bool {
				return m.BackupPolicy[0].Regular[0].Retention[0].Duration == num(2) && m.DataLock == str("") && m.SkipIntervalMins == num(0)
			},
		},
		"remove description": {
			config: []string{`"description": "Gold policy",`, ``},
			check:  func(m BackupPolicyModel) bool { return m.Description.IsNull() },
		},
		"remove skip_interval_mins": {
			state: []string{`"skip_interval_mins": 0`, `"skip_interval_mins": 30`},
			check: func(m BackupPolicyModel) bool { return m.SkipIntervalMins.IsNull() },
		},
		"remove is_cbs_enabled": {
			state: []string{`"is_cbs_enabled": false`, `"is_cbs_enabled": true`},
			check: func(m BackupPolicyModel) bool { return m.IsCBSEnabled.IsNull() },
		},
		"remove day_of_week": {
			config: []string{month, `"month_schedule": [{"week_of_month": "First"}]`},
			check: func(m BackupPolicyModel) bool {
				return m.BackupPolicy[0].BMR[0].Schedule[0].MonthSchedule[0].DayOfWeek.IsNull()
			},
		},
		"remove an optional block": {
			config: []string{`"cdp": [{"retention": [{"unit": "Hours", "duration": 4}]}],`, ``},
			check:  func(m BackupPolicyModel) bool { return len(m.BackupPolicy[0].CDP) == 0 },
		},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			m := model(t, s.plan(s.upgrade(edit(t, legacyState, tt.state...)), s.value(edit(t, legacyConfig, tt.config...))))
			if !tt.check(m) {
				t.Errorf("planned %+v", m)
			}
			if m.ID != str("1:2:3") {
				t.Errorf("id = %s, want it kept", m.ID)
			}
			if !m.LastModificationTimeUsecs.IsUnknown() {
				t.Errorf("last_modification_time_usecs = %s, want unknown because the cluster changes it", m.LastModificationTimeUsecs)
			}
		})
	}
}

func TestPlan_configuredLastModificationTimeIsKept(t *testing.T) {
	s := newServer(t)
	config := edit(t, legacyConfig, `"description": "Gold policy"`, `"last_modification_time_usecs": 42`)
	if got := model(t, s.plan(s.upgrade(legacyState), s.value(config))).LastModificationTimeUsecs; got != num(42) {
		t.Errorf("last_modification_time_usecs = %s, want 42", got)
	}
}

// Attributes and dynamic blocks can depend on resources that do not exist yet.
func TestPlan_unknownConfig(t *testing.T) {
	s := newServer(t)
	config, err := tftypes.Transform(s.value(legacyConfig), func(p *tftypes.AttributePath, v tftypes.Value) (tftypes.Value, error) {
		steps := p.Steps()
		if len(steps) == 0 {
			return v, nil
		}
		switch steps[len(steps)-1] {
		case tftypes.AttributeName("description"), tftypes.AttributeName("run_timeouts"), tftypes.AttributeName("day_of_month"):
			return tftypes.NewValue(v.Type(), tftypes.UnknownValue), nil
		}
		return v, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for name, prior := range map[string]tftypes.Value{"create": tftypes.NewValue(s.typ, nil), "update": s.upgrade(legacyState)} {
		t.Run(name, func(t *testing.T) {
			var attrs map[string]tftypes.Value
			must(t, s.plan(prior, config).As(&attrs))
			if attrs["description"].IsKnown() {
				t.Errorf("description = %s, want unknown", attrs["description"])
			}
		})
	}
}

func TestPlan_destroy(t *testing.T) {
	s := newServer(t)
	null := tftypes.NewValue(s.typ, nil)
	resp, err := s.PlanResourceChange(context.Background(), &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "cohesity_" + ResourceCohesityBackupPolicy,
		PriorState:       s.dynamic(s.upgrade(legacyState)),
		ProposedNewState: s.dynamic(null),
		Config:           s.dynamic(null),
	})
	if err != nil {
		t.Fatal(err)
	}
	s.noErrors(resp.Diagnostics)
}

func TestValidateConfig(t *testing.T) {
	const (
		retention = `"retention": [{"unit": "Weeks", "duration": 1}]`
		regular   = `"regular": [{` + retention + `}]`
		name      = `"name": "gold"`
		cbs       = name + `, "is_cbs_enabled": true`
	)
	tests := map[string]struct {
		config string
		edits  []string
		valid  bool
	}{
		"all blocks":                   {legacyConfig, nil, true},
		"minimal":                      {minimalConfig, nil, true},
		"no backup_policy":             {`{"name": "gold"}`, nil, false},
		"two backup_policy":            {minimalConfig, []string{`"backup_policy": [`, `"backup_policy": [{` + regular + `}, `}, false},
		"no regular":                   {`{"name": "gold", "backup_policy": [{}]}`, nil, false},
		"no retention, no schedule":    {minimalConfig, []string{retention, ``}, true}, // left to the cluster
		"two retention":                {minimalConfig, []string{`"retention": [`, `"retention": [{"unit": "Days", "duration": 1}, `}, false},
		"two retry_options":            {legacyConfig, []string{`"retry_options": [{}]`, `"retry_options": [{}, {}]`}, false},
		"zero duration":                {minimalConfig, []string{`"duration": 1`, `"duration": 0`}, false},
		"unknown unit":                 {minimalConfig, []string{`"Weeks"`, `"weeks"`}, false},
		"unknown weekday":              {legacyConfig, []string{`"Monday"`, `"Mon"`}, false},
		"cdp retention in days":        {legacyConfig, []string{`"unit": "Hours", "duration": 4`, `"unit": "Days", "duration": 4`}, false},
		"full ProtectOnce":             {legacyConfig, []string{`"full": [{"unit": "Months"`, `"full": [{"unit": "ProtectOnce"`}, true},
		"incremental ProtectOnce":      {legacyConfig, []string{`"incremental": [{"unit": "Weeks"`, `"incremental": [{"unit": "ProtectOnce"`}, false},
		"incremental, no retention":    {minimalConfig, []string{retention, incremental}, false},
		"full, no retention":           {minimalConfig, []string{retention, `"full": ` + weekly}, false},
		"full with CBS":                {minimalConfig, []string{retention, `"full": ` + weekly + `, ` + retention, name, cbs}, false},
		"full_backups":                 {minimalConfig, []string{retention, fullBackups + `, ` + incremental + `, ` + retention, name, cbs}, true},
		"full_backups without CBS":     {minimalConfig, []string{retention, fullBackups + `, ` + incremental + `, ` + retention}, false},
		"full_backups only":            {minimalConfig, []string{retention, fullBackups, name, cbs}, true},
		"full_backups only, retention": {minimalConfig, []string{retention, fullBackups + `, ` + retention, name, cbs}, false},
		"full and full_backups":        {minimalConfig, []string{retention, fullBackups + `, "full": ` + weekly + `, ` + retention, name, cbs}, false},
		"full_backups needs retention": {minimalConfig, []string{retention, `"full_backups": [{"schedule": ` + weekly + `}]`, name, cbs}, false},
		"full_backups needs schedule":  {minimalConfig, []string{retention, `"full_backups": [{` + retention + `}]`, name, cbs}, false},
		"archival target":              {minimalConfig, []string{retention, archivalTarget + `, ` + retention}, true},
		"local target":                 {minimalConfig, []string{retention, `"primary_backup_target": {"target_type": "Local"}, ` + retention}, true},
		"archival target without ID":   {minimalConfig, []string{retention, `"primary_backup_target": {"target_type": "Archival"}, ` + retention}, false},
		"local target with ID":         {minimalConfig, []string{retention, archivalTarget + `, ` + retention, `"Archival"`, `"Local"`}, false},
		"unknown target type":          {minimalConfig, []string{retention, archivalTarget + `, ` + retention, `"Archival"`, `"Cloud"`}, false},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			s := newServer(t)
			resp, err := s.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
				TypeName: "cohesity_" + ResourceCohesityBackupPolicy,
				Config:   s.dynamic(s.value(edit(t, tt.config, tt.edits...))),
			})
			if err != nil {
				t.Fatal(err)
			}
			if valid := len(resp.Diagnostics) == 0; valid != tt.valid {
				for _, d := range resp.Diagnostics {
					t.Logf("%s: %s", d.Summary, d.Detail)
				}
				t.Errorf("valid = %v, want %v", valid, tt.valid)
			}
		})
	}
}

var (
	str = types.StringValue
	num = types.Int64Value
)

func days(names ...string) types.List {
	elems := make([]attr.Value, len(names))
	for i, n := range names {
		elems[i] = str(n)
	}
	return types.ListValueMust(types.StringType, elems)
}

func frequency(n int64) []BackupPolicyFrequency { return []BackupPolicyFrequency{{Frequency: num(n)}} }

var noTarget = types.ObjectNull(primaryBackupTargetTypes)

// target returns a primary_backup_target, without archival_target_settings if id is 0.
func target(targetType string, id int64) types.Object {
	settings := types.ObjectNull(archivalTargetSettingsTypes)
	if id != 0 {
		settings = types.ObjectValueMust(archivalTargetSettingsTypes, map[string]attr.Value{BackupPolicyFieldTargetID: num(id)})
	}
	return types.ObjectValueMust(primaryBackupTargetTypes, map[string]attr.Value{
		BackupPolicyFieldTargetType:             str(targetType),
		BackupPolicyFieldArchivalTargetSettings: settings,
	})
}

func simpleRetention(unit string, duration int64) []BackupPolicyRetention {
	return []BackupPolicyRetention{{Unit: str(unit), Duration: num(duration)}}
}

func lockedRetention(unit string, duration int64) []BackupPolicyRetention {
	r := simpleRetention(unit, duration)
	r[0].DataLockConfig = []BackupPolicyDataLockConfig{{
		Mode: str("Compliance"), Unit: str("Days"), Duration: num(2), EnableWormOnExternalTarget: types.BoolValue(true),
	}}
	return r
}

// fullModel sets every attribute and block. Its schedules combine all schedule types, so that
// each one is covered; a real policy has only the one that matches the unit.
func fullModel() BackupPolicyModel {
	incremental := func(n int64) []BackupPolicyIncrementalSchedule {
		return []BackupPolicyIncrementalSchedule{{
			Unit:           str("Minutes"),
			MinuteSchedule: frequency(n),
			HourSchedule:   frequency(n + 1),
			DaySchedule:    frequency(n + 2),
			WeekSchedule:   []BackupPolicyWeekSchedule{{DayOfWeek: days("Monday", "Friday")}},
			MonthSchedule:  []BackupPolicyMonthSchedule{{DayOfWeek: days("Sunday"), WeekOfMonth: str("First"), DayOfMonth: num(n + 3)}},
			YearSchedule:   []BackupPolicyYearSchedule{{DayOfYear: str("Last")}},
		}}
	}
	full := func(n int64) []BackupPolicyFullSchedule {
		return []BackupPolicyFullSchedule{{
			Unit:          str("Days"),
			DaySchedule:   frequency(n),
			WeekSchedule:  []BackupPolicyWeekSchedule{{DayOfWeek: days("Tuesday")}},
			MonthSchedule: []BackupPolicyMonthSchedule{{DayOfWeek: days("Saturday"), WeekOfMonth: str("Last"), DayOfMonth: num(n + 1)}},
			YearSchedule:  []BackupPolicyYearSchedule{{DayOfYear: str("First")}},
		}}
	}
	return BackupPolicyModel{
		ID:                                  str("1:2:3"),
		Name:                                str("gold"),
		Description:                         str("Gold policy"),
		DataLock:                            str("Administrative"),
		Version:                             num(2),
		IsCBSEnabled:                        types.BoolValue(true),
		LastModificationTimeUsecs:           num(1700000000000001),
		SkipIntervalMins:                    num(30),
		EnableSmartLocalRetentionAdjustment: types.BoolValue(true),
		RetryOptions:                        []BackupPolicyRetryOptions{{Retries: num(4), RetryIntervalMins: num(6)}},
		BackupPolicy: []BackupPolicySettings{{
			Regular: []BackupPolicyRegular{{
				Incremental: incremental(10),
				Full:        full(20),
				FullBackups: []BackupPolicyFullBackup{{Schedule: full(25), Retention: lockedRetention("Months", 7)}},
				Retention:   lockedRetention("Weeks", 1),

				PrimaryBackupTarget: target(targetTypeArchival, 1491),
			}},
			Log: []BackupPolicyLog{{
				Schedule:  []BackupPolicyLogSchedule{{Unit: str("Hours"), MinuteSchedule: frequency(30), HourSchedule: frequency(31)}},
				Retention: lockedRetention("Days", 3),
			}},
			BMR:                  []BackupPolicyBMR{{Schedule: full(8), Retention: lockedRetention("Months", 4)}},
			CDP:                  []BackupPolicyCDP{{Retention: lockedRetention("Hours", 5)}},
			StorageArraySnapshot: []BackupPolicyStorageArraySnapshot{{Schedule: incremental(3), Retention: lockedRetention("Years", 6)}},
			RunTimeouts: []BackupPolicyRunTimeout{
				{TimeoutMinutes: num(60), BackupType: str("kLog")},
				{TimeoutMinutes: num(120), BackupType: str("kFull")},
			},
		}},
	}
}

// minimalModel sets only what the schema requires.
func minimalModel() BackupPolicyModel {
	return BackupPolicyModel{
		Name:    str("gold"),
		Version: num(1),
		BackupPolicy: []BackupPolicySettings{{
			Regular: []BackupPolicyRegular{{Retention: simpleRetention("Weeks", 1), PrimaryBackupTarget: noTarget}},
		}},
	}
}

func expandJSON(t *testing.T, m BackupPolicyModel) string {
	t.Helper()
	req, diags := m.toAPI(context.Background())
	if diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// dropNulls removes null fields: the API models have no omitempty on some lists, such as
// blackoutWindow, and send null for them. v2.1.4 did the same.
func dropNulls(v any) {
	switch v := v.(type) {
	case map[string]any:
		for k, e := range v {
			if e == nil {
				delete(v, k)
			}
			dropNulls(e)
		}
	case []any:
		for _, e := range v {
			dropNulls(e)
		}
	}
}

func assertJSON(t *testing.T, got, want string) {
	t.Helper()
	var g, w any
	if err := json.Unmarshal([]byte(got), &g); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &w); err != nil {
		t.Fatalf("want is not JSON: %v", err)
	}
	dropNulls(g)
	dropNulls(w)
	if !reflect.DeepEqual(g, w) {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestToAPI_allFields(t *testing.T) {
	const lock = `"dataLockConfig": {"mode": "Compliance", "unit": "Days", "duration": 2, "enableWormOnExternalTarget": true}`
	assertJSON(t, expandJSON(t, fullModel()), `{
		"name": "gold",
		"description": "Gold policy",
		"dataLock": "Administrative",
		"isCBSEnabled": true,
		"lastModificationTimeUsecs": 1700000000000001,
		"skipIntervalMins": 30,
		"enableSmartLocalRetentionAdjustment": true,
		"retryOptions": {"retries": 4, "retryIntervalMins": 6},
		"backupPolicy": {
			"regular": {
				"incremental": {"schedule": {
					"unit": "Minutes",
					"minuteSchedule": {"frequency": 10},
					"hourSchedule": {"frequency": 11},
					"daySchedule": {"frequency": 12},
					"weekSchedule": {"dayOfWeek": ["Monday", "Friday"]},
					"monthSchedule": {"dayOfWeek": ["Sunday"], "weekOfMonth": "First", "dayOfMonth": 13},
					"yearSchedule": {"dayOfYear": "Last"}
				}},
				"full": {"schedule": {
					"unit": "Days",
					"daySchedule": {"frequency": 20},
					"weekSchedule": {"dayOfWeek": ["Tuesday"]},
					"monthSchedule": {"dayOfWeek": ["Saturday"], "weekOfMonth": "Last", "dayOfMonth": 21},
					"yearSchedule": {"dayOfYear": "First"}
				}},
				"fullBackups": [{
					"schedule": {
						"unit": "Days",
						"daySchedule": {"frequency": 25},
						"weekSchedule": {"dayOfWeek": ["Tuesday"]},
						"monthSchedule": {"dayOfWeek": ["Saturday"], "weekOfMonth": "Last", "dayOfMonth": 26},
						"yearSchedule": {"dayOfYear": "First"}
					},
					"retention": {"unit": "Months", "duration": 7, `+lock+`}
				}],
				"retention": {"unit": "Weeks", "duration": 1, `+lock+`},
				"primaryBackupTarget": {"targetType": "Archival", "archivalTargetSettings": {"targetId": 1491}}
			},
			"log": {
				"schedule": {"unit": "Hours", "minuteSchedule": {"frequency": 30}, "hourSchedule": {"frequency": 31}},
				"retention": {"unit": "Days", "duration": 3, `+lock+`}
			},
			"bmr": {
				"schedule": {
					"unit": "Days",
					"daySchedule": {"frequency": 8},
					"weekSchedule": {"dayOfWeek": ["Tuesday"]},
					"monthSchedule": {"dayOfWeek": ["Saturday"], "weekOfMonth": "Last", "dayOfMonth": 9},
					"yearSchedule": {"dayOfYear": "First"}
				},
				"retention": {"unit": "Months", "duration": 4, `+lock+`}
			},
			"cdp": {"retention": {"unit": "Hours", "duration": 5, `+lock+`}},
			"storageArraySnapshot": {
				"schedule": {
					"unit": "Minutes",
					"minuteSchedule": {"frequency": 3},
					"hourSchedule": {"frequency": 4},
					"daySchedule": {"frequency": 5},
					"weekSchedule": {"dayOfWeek": ["Monday", "Friday"]},
					"monthSchedule": {"dayOfWeek": ["Sunday"], "weekOfMonth": "First", "dayOfMonth": 6},
					"yearSchedule": {"dayOfYear": "Last"}
				},
				"retention": {"unit": "Years", "duration": 6, `+lock+`}
			},
			"runTimeouts": [
				{"timeoutMins": 60, "backupType": "kLog"},
				{"timeoutMins": 120, "backupType": "kFull"}
			]
		}
	}`)
}

func TestToAPI_unsetFieldsAreOmitted(t *testing.T) {
	const want = `{
		"name": "gold",
		"backupPolicy": {
			"regular": {
				"incremental": {"schedule": {"unit": "Months", "monthSchedule": {"dayOfMonth": 18}}},
				"retention": {"unit": "Weeks", "duration": 1}
			},
			"runTimeouts": [{}]
		}
	}`
	model := func(month BackupPolicyMonthSchedule, timeout BackupPolicyRunTimeout) BackupPolicyModel {
		m := minimalModel()
		m.BackupPolicy[0].Regular[0].Incremental = []BackupPolicyIncrementalSchedule{{Unit: str("Months"), MonthSchedule: []BackupPolicyMonthSchedule{month}}}
		m.BackupPolicy[0].RunTimeouts = []BackupPolicyRunTimeout{timeout}
		return m
	}

	t.Run("null", func(t *testing.T) {
		m := model(BackupPolicyMonthSchedule{DayOfMonth: num(18)}, BackupPolicyRunTimeout{})
		assertJSON(t, expandJSON(t, m), want)
	})
	t.Run("unknown", func(t *testing.T) {
		m := model(BackupPolicyMonthSchedule{DayOfWeek: types.ListUnknown(types.StringType), WeekOfMonth: types.StringUnknown(), DayOfMonth: num(18)},
			BackupPolicyRunTimeout{TimeoutMinutes: types.Int64Unknown(), BackupType: types.StringUnknown()})
		m.ID = types.StringUnknown()
		m.Description = types.StringUnknown()
		m.DataLock = types.StringUnknown()
		m.IsCBSEnabled = types.BoolUnknown()
		m.SkipIntervalMins = types.Int64Unknown()
		m.LastModificationTimeUsecs = types.Int64Unknown()
		assertJSON(t, expandJSON(t, m), want)
	})
	// v2.1.4 stored these zero values for unset attributes. "" is not a valid enum value in
	// the API, and no month has a day 0.
	t.Run("zero values from v2.1.4 state", func(t *testing.T) {
		m := model(BackupPolicyMonthSchedule{DayOfWeek: days(), WeekOfMonth: str(""), DayOfMonth: num(18)}, BackupPolicyRunTimeout{BackupType: str("")})
		m.DataLock = str("")
		m.SkipIntervalMins = num(0)
		m.LastModificationTimeUsecs = num(0)
		assertJSON(t, expandJSON(t, m), want)
	})
	t.Run("zero day_of_month", func(t *testing.T) {
		m := model(BackupPolicyMonthSchedule{DayOfWeek: days("Sunday"), WeekOfMonth: str("First"), DayOfMonth: num(0)}, BackupPolicyRunTimeout{})
		if got := expandJSON(t, m); strings.Contains(got, "dayOfMonth") {
			t.Errorf("dayOfMonth must be omitted: %s", got)
		}
	})
}

func TestToAPI_falseIsSent(t *testing.T) {
	m := minimalModel()
	m.IsCBSEnabled = types.BoolValue(false)
	m.EnableSmartLocalRetentionAdjustment = types.BoolValue(false)
	retention := lockedRetention("Weeks", 1)
	retention[0].DataLockConfig[0].EnableWormOnExternalTarget = types.BoolValue(false)
	m.BackupPolicy[0].Regular[0].Retention = retention

	got := expandJSON(t, m)
	for _, want := range []string{`"isCBSEnabled":false`, `"enableSmartLocalRetentionAdjustment":false`, `"enableWormOnExternalTarget":false`} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
}

func TestToAPI_int32Overflow(t *testing.T) {
	tests := map[string]func(*BackupPolicyModel, types.Int64){
		"skip_interval_mins":  func(m *BackupPolicyModel, v types.Int64) { m.SkipIntervalMins = v },
		"retries":             func(m *BackupPolicyModel, v types.Int64) { m.RetryOptions[0].Retries = v },
		"retry_interval_mins": func(m *BackupPolicyModel, v types.Int64) { m.RetryOptions[0].RetryIntervalMins = v },
		"duration":            func(m *BackupPolicyModel, v types.Int64) { m.BackupPolicy[0].CDP[0].Retention[0].Duration = v },
		"day_of_month": func(m *BackupPolicyModel, v types.Int64) {
			m.BackupPolicy[0].Regular[0].Full[0].MonthSchedule[0].DayOfMonth = v
		},
	}
	for name, set := range tests {
		t.Run(name, func(t *testing.T) {
			for _, n := range []int64{math.MaxInt32 + 1, math.MinInt32 - 1} {
				m := fullModel()
				set(&m, num(n))
				_, diags := m.toAPI(context.Background())
				if diags.ErrorsCount() != 1 || !strings.HasPrefix(diags[0].Detail(), name+" must be between") {
					t.Errorf("%d: diagnostics = %v, want one about %s", n, diags, name)
				}
			}
			m := fullModel()
			set(&m, num(math.MaxInt32))
			if _, diags := m.toAPI(context.Background()); diags.HasError() {
				t.Errorf("max int32: %v", diags)
			}
		})
	}
}

// An update sends the whole policy, so settings this resource does not manage must survive.
func TestApplyTo_keepsUnmanagedSettings(t *testing.T) {
	const current = `{
		"name": "old",
		"description": "old",
		"dataLock": "Compliance",
		"skipIntervalMins": 5,
		"isCBSEnabled": true,
		"retryOptions": {"retries": 9, "retryIntervalMins": 9},
		"blackoutWindow": [{"day": "Sunday", "startTime": {"hour": 1, "minute": 0}, "endTime": {"hour": 2, "minute": 0}}],
		"extendedRetention": [{"schedule": {"unit": "Weeks", "frequency": 1}, "retention": {"unit": "Months", "duration": 1}}],
		"remoteTargetPolicy": {"replicationTargets": [{"schedule": {"unit": "Runs"}, "retention": {"unit": "Days", "duration": 1}, "targetType": "RemoteCluster"}]},
		"backupPolicy": {
			"regular": {
				"incremental": {"schedule": {"unit": "Days", "daySchedule": {"frequency": 1}}},
				"full": {"schedule": {"unit": "Days", "daySchedule": {"frequency": 7}}},
				"retention": {"unit": "Days", "duration": 9},
				"primaryBackupTarget": {"targetType": "Archival", "archivalTargetSettings": {"targetId": 7}}
			},
			"log": {"schedule": {"unit": "Hours", "hourSchedule": {"frequency": 1}}, "retention": {"unit": "Days", "duration": 9}},
			"runTimeouts": [{"timeoutMins": 1, "backupType": "kFull"}]
		}
	}`
	var p models.ProtectionPolicy
	if err := json.Unmarshal([]byte(current), &p); err != nil {
		t.Fatal(err)
	}
	before, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	if diags := minimalModel().applyTo(context.Background(), &p); diags.HasError() {
		t.Fatal(diags)
	}
	after, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}

	var was, want map[string]any
	if err := json.Unmarshal(before, &was); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(expandJSON(t, minimalModel())), &want); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"blackoutWindow", "extendedRetention", "remoteTargetPolicy"} {
		if was[k] == nil {
			t.Fatalf("%s missing from the test policy: %s", k, before)
		}
		want[k] = was[k]
	}
	regular := func(m map[string]any) map[string]any {
		return m["backupPolicy"].(map[string]any)["regular"].(map[string]any)
	}
	regular(want)["primaryBackupTarget"] = regular(was)["primaryBackupTarget"]
	wantJSON, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	assertJSON(t, string(after), string(wantJSON))
}

func TestApplyTo_version(t *testing.T) {
	for name, tt := range map[string]struct {
		current string
		wantCBS bool
	}{
		"create":                              {`{}`, false},
		"no version":                          {`{"backupPolicy": {"regular": {"fullBackups": null}}}`, false},
		"version 0":                           {`{"version": 0, "backupPolicy": {"regular": {"fullBackups": null}}}`, false},
		"version 1, multiple schedules":       {`{"version": 1, "backupPolicy": {"regular": {"fullBackups": []}}}`, true},
		"version 1 sent by v2.1.4 before 7.3": {`{"version": 1, "backupPolicy": {"regular": {"fullBackups": null}}}`, false},
	} {
		t.Run(name, func(t *testing.T) {
			var p models.ProtectionPolicy
			must(t, json.Unmarshal([]byte(tt.current), &p))
			m := minimalModel()
			m.IsCBSEnabled = types.BoolValue(false) // v2.1.4 state when not configured
			if diags := m.applyTo(context.Background(), &p); diags.HasError() {
				t.Fatal(diags)
			}
			if p.Version != nil {
				t.Errorf("version = %d, want it omitted", *p.Version)
			}
			if p.IsCBSEnabled == nil || *p.IsCBSEnabled != tt.wantCBS {
				t.Errorf("isCBSEnabled = %v, want %v", p.IsCBSEnabled, tt.wantCBS)
			}
		})
	}
}

func flattenJSON(t *testing.T, prior BackupPolicyModel, response string) BackupPolicyModel {
	t.Helper()
	var p models.ProtectionPolicyResponse
	if err := json.Unmarshal([]byte(response), &p); err != nil {
		t.Fatal(err)
	}
	if diags := prior.fromAPI(context.Background(), &p); diags.HasError() {
		t.Fatalf("diagnostics: %v", diags)
	}
	return prior
}

func assertModel(t *testing.T, got, want BackupPolicyModel) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got\n%+v\nwant\n%+v", got, want)
	}
}

// TestToAPI_allFields pins the JSON names, so reading back what was sent covers the
// response mapping, including full_backups and enable_worm_on_external_target, which
// v2.1.4 did not read.
func TestFromAPI_roundTrip(t *testing.T) {
	for name, m := range map[string]BackupPolicyModel{"all fields": fullModel(), "minimal": minimalModel()} {
		t.Run(name, func(t *testing.T) {
			response := expandJSON(t, m)
			t.Run("refresh", func(t *testing.T) { assertModel(t, flattenJSON(t, m, response), m) })
			t.Run("import", func(t *testing.T) {
				want := m
				want.Version = num(0) // not sent, so not in the response
				assertModel(t, flattenJSON(t, BackupPolicyModel{ID: m.ID}, response), want)
			})
		})
	}
}

func TestFromAPI_id(t *testing.T) {
	if got := flattenJSON(t, BackupPolicyModel{ID: str("old")}, `{"id": "1:2:3"}`).ID; got != str("1:2:3") {
		t.Errorf("id = %s", got)
	}
	if got := flattenJSON(t, BackupPolicyModel{ID: str("old")}, `{}`).ID; got != str("old") {
		t.Errorf("id = %s, want the prior ID when the response has none", got)
	}
}

func TestFromAPI_absentPolicyClearsBlocks(t *testing.T) {
	m := flattenJSON(t, fullModel(), `{"name": "gold"}`)
	if m.BackupPolicy != nil || m.RetryOptions != nil {
		t.Errorf("blocks must be removed: %+v", m)
	}
	m = flattenJSON(t, fullModel(), `{"name": "gold", "backupPolicy": {"regular": {"retention": {"unit": "Weeks", "duration": 1}}}}`)
	if want := minimalModel().BackupPolicy; !reflect.DeepEqual(m.BackupPolicy, want) {
		t.Errorf("got %+v, want %+v", m.BackupPolicy, want)
	}
}

func TestFromAPI_retryOptions(t *testing.T) {
	block := func(retries, interval int64) []BackupPolicyRetryOptions {
		return []BackupPolicyRetryOptions{{Retries: num(retries), RetryIntervalMins: num(interval)}}
	}
	tests := map[string]struct {
		prior    []BackupPolicyRetryOptions
		response string
		want     []BackupPolicyRetryOptions
	}{
		"absent":                              {block(3, 5), `{}`, nil},
		"defaults, not configured":            {nil, `{"retryOptions": {"retries": 3, "retryIntervalMins": 5}}`, nil},
		"defaults, configured":                {block(4, 6), `{"retryOptions": {"retries": 3, "retryIntervalMins": 5}}`, block(3, 5)},
		"changed on cluster, not configured":  {nil, `{"retryOptions": {"retries": 4, "retryIntervalMins": 5}}`, block(4, 5)},
		"interval changed, not configured":    {nil, `{"retryOptions": {"retries": 3, "retryIntervalMins": 6}}`, block(3, 6)},
		"retries disabled, configured before": {block(3, 5), `{"retryOptions": {"retries": 0, "retryIntervalMins": 5}}`, block(0, 5)},
		"retries disabled, not configured":    {nil, `{"retryOptions": {"retries": 0, "retryIntervalMins": 5}}`, block(0, 5)},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			got := flattenJSON(t, BackupPolicyModel{RetryOptions: tt.prior}, tt.response).RetryOptions
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got %+v, want %+v", got, tt.want)
			}
		})
	}
}

// Every refresh of an unchanged policy must reproduce prior state, whether an unset
// attribute is null (this provider) or zero (v2.1.4), and whether the cluster leaves the
// field out or returns a zero.
func TestFromAPI_unsetAttributes(t *testing.T) {
	model := func(s types.String, i types.Int64, b types.Bool, l types.List) BackupPolicyModel {
		m := minimalModel()
		m.Description, m.DataLock = s, s
		m.IsCBSEnabled, m.EnableSmartLocalRetentionAdjustment = b, b
		m.SkipIntervalMins, m.LastModificationTimeUsecs = i, i
		retention := lockedRetention("Weeks", 1)
		retention[0].DataLockConfig[0].EnableWormOnExternalTarget = b
		month := []BackupPolicyMonthSchedule{{DayOfWeek: l, WeekOfMonth: s, DayOfMonth: i}}
		m.BackupPolicy[0].Regular = []BackupPolicyRegular{{
			Full:                []BackupPolicyFullSchedule{{Unit: str("Months"), MonthSchedule: month}},
			Retention:           retention,
			PrimaryBackupTarget: noTarget,
		}}
		m.BackupPolicy[0].StorageArraySnapshot = []BackupPolicyStorageArraySnapshot{{
			Schedule:  []BackupPolicyIncrementalSchedule{{Unit: str("Months"), MonthSchedule: month}},
			Retention: retention,
		}}
		m.BackupPolicy[0].RunTimeouts = []BackupPolicyRunTimeout{{TimeoutMinutes: i, BackupType: s}}
		return m
	}
	null := model(types.StringNull(), types.Int64Null(), types.BoolNull(), types.ListNull(types.StringType))
	zero := model(str(""), num(0), types.BoolValue(false), days())
	set := model(str("x"), num(7), types.BoolValue(true), days("Sunday"))

	const absent = `{"name": "gold", "version": 1, "backupPolicy": {
		"regular": {
			"full": {"schedule": {"unit": "Months", "monthSchedule": {}}},
			"retention": {"unit": "Weeks", "duration": 1, "dataLockConfig": {"mode": "Compliance", "unit": "Days", "duration": 2}}
		},
		"storageArraySnapshot": {
			"schedule": {"unit": "Months", "monthSchedule": {}},
			"retention": {"unit": "Weeks", "duration": 1, "dataLockConfig": {"mode": "Compliance", "unit": "Days", "duration": 2}}
		},
		"runTimeouts": [{}]
	}}`
	const zeros = `{"name": "gold", "version": 1, "description": "", "dataLock": "", "isCBSEnabled": false,
		"enableSmartLocalRetentionAdjustment": false, "skipIntervalMins": 0, "lastModificationTimeUsecs": 0, "backupPolicy": {
		"regular": {
			"full": {"schedule": {"unit": "Months", "monthSchedule": {"dayOfWeek": [], "weekOfMonth": "", "dayOfMonth": 0}}},
			"retention": {"unit": "Weeks", "duration": 1, "dataLockConfig": {"mode": "Compliance", "unit": "Days", "duration": 2, "enableWormOnExternalTarget": false}}
		},
		"storageArraySnapshot": {
			"schedule": {"unit": "Months", "monthSchedule": {"dayOfWeek": [], "weekOfMonth": "", "dayOfMonth": 0}},
			"retention": {"unit": "Weeks", "duration": 1, "dataLockConfig": {"mode": "Compliance", "unit": "Days", "duration": 2, "enableWormOnExternalTarget": false}}
		},
		"runTimeouts": [{"timeoutMins": 0, "backupType": ""}]
	}}`

	tests := map[string]struct {
		prior    BackupPolicyModel
		response string
		want     BackupPolicyModel
	}{
		"null stays null, field absent": {null, absent, null},
		"null stays null, field zero":   {null, zeros, null},
		"zero stays zero, field absent": {zero, absent, zero},
		"zero stays zero, field zero":   {zero, zeros, zero},
		"set value reset to zero":       {set, zeros, zero},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) { assertModel(t, flattenJSON(t, tt.prior, tt.response), tt.want) })
	}
	t.Run("set value removed", func(t *testing.T) {
		got := flattenJSON(t, set, absent)
		if !got.Description.IsNull() || !got.EnableSmartLocalRetentionAdjustment.IsNull() {
			t.Errorf("got %+v, want null", got)
		}
		// The cluster never returns these, so their absence says nothing.
		if got.IsCBSEnabled != set.IsCBSEnabled || got.SkipIntervalMins != set.SkipIntervalMins || got.DataLock != set.DataLock {
			t.Errorf("got %+v, want the values in state", got)
		}
	})
}

// Values changed outside Terraform must reach state so the next plan reverts them.
func TestFromAPI_drift(t *testing.T) {
	for name, prior := range map[string]BackupPolicyModel{"from null": minimalModel(), "from other values": fullModel()} {
		t.Run(name, func(t *testing.T) {
			got := flattenJSON(t, prior, `{"name": "new", "description": "d", "skipIntervalMins": 9, "isCBSEnabled": true,
				"backupPolicy": {"regular": {
					"fullBackups": [
						{"schedule": {"unit": "ProtectOnce"}, "retention": {"unit": "Days", "duration": 1}},
						{"schedule": {"unit": "Days", "daySchedule": {"frequency": 2}}, "retention": {"unit": "Days", "duration": 2}}
					],
					"retention": {"unit": "Days", "duration": 8}}}}`)
			if got.Name != str("new") || got.Description != str("d") || got.SkipIntervalMins != num(9) || !got.IsCBSEnabled.ValueBool() {
				t.Errorf("top-level attributes = %+v", got)
			}
			want := []BackupPolicyRegular{{
				FullBackups: []BackupPolicyFullBackup{
					{Schedule: []BackupPolicyFullSchedule{{Unit: str("ProtectOnce")}}, Retention: simpleRetention("Days", 1)},
					{Schedule: []BackupPolicyFullSchedule{{Unit: str("Days"), DaySchedule: frequency(2)}}, Retention: simpleRetention("Days", 2)},
				},
				Retention:           simpleRetention("Days", 8),
				PrimaryBackupTarget: noTarget,
			}}
			if got := got.BackupPolicy[0].Regular; !reflect.DeepEqual(got, want) {
				t.Errorf("regular = %+v, want %+v", got, want)
			}
		})
	}
}

func TestFromAPI_importedCBS(t *testing.T) {
	const policy = `{"name": "gold", "version": 1, "backupPolicy": {"regular": {"fullBackups": %s}}}`
	const full = `[{"schedule": {"unit": "Days", "daySchedule": {"frequency": 2}}, "retention": {"unit": "Days", "duration": 2}}]`
	for name, tt := range map[string]struct {
		prior       BackupPolicyModel
		fullBackups string
		want        types.Bool
	}{
		"import":                        {BackupPolicyModel{}, full, types.BoolValue(true)},
		"import, no full_backups":       {BackupPolicyModel{}, `[]`, types.BoolNull()},
		"refresh, not configured":       {BackupPolicyModel{Name: str("gold")}, full, types.BoolNull()},
		"refresh, false in SDKv2 state": {BackupPolicyModel{Name: str("gold"), IsCBSEnabled: types.BoolValue(false)}, full, types.BoolValue(false)},
	} {
		t.Run(name, func(t *testing.T) {
			if got := flattenJSON(t, tt.prior, fmt.Sprintf(policy, tt.fullBackups)).IsCBSEnabled; got != tt.want {
				t.Errorf("is_cbs_enabled = %s, want %s", got, tt.want)
			}
		})
	}
}

func TestPrimaryBackupTarget_fromAPI(t *testing.T) {
	const archival = `{"targetType": "Archival", "archivalTargetSettings": {"targetId": 1491, "targetName": "vault"}}`
	for name, tt := range map[string]struct {
		prior    types.Object
		response string
		want     types.Object
	}{
		"absent, not configured": {noTarget, `null`, noTarget},
		"absent, unknown":        {types.ObjectUnknown(primaryBackupTargetTypes), `null`, noTarget},
		"absent, Local":          {target(targetTypeLocal, 0), `null`, target(targetTypeLocal, 0)},
		"absent, Archival":       {target(targetTypeArchival, 1491), `null`, noTarget},
		"no type":                {noTarget, `{"useDefaultBackupTarget": true}`, noTarget},
		"archival":               {noTarget, archival, target(targetTypeArchival, 1491)},
		"archival, Local":        {target(targetTypeLocal, 0), archival, target(targetTypeArchival, 1491)},
	} {
		t.Run(name, func(t *testing.T) {
			prior := minimalModel()
			prior.BackupPolicy[0].Regular[0].PrimaryBackupTarget = tt.prior
			m := flattenJSON(t, prior, `{"name": "gold", "backupPolicy": {"regular": {"primaryBackupTarget": `+tt.response+`}}}`)
			if got := m.BackupPolicy[0].Regular[0].PrimaryBackupTarget; !got.Equal(tt.want) {
				t.Errorf("got %s, want %s", got, tt.want)
			}
		})
	}
}

func TestPrimaryBackupTarget_applyTo(t *testing.T) {
	const tiered = `{"targetType": "Archival", "archivalTargetSettings": {"targetId": 1491, "tierSettings": {"cloudPlatform": "AWS"}}}`
	for name, tt := range map[string]struct {
		current string
		target  types.Object
		want    string
	}{
		"create, not configured": {`null`, types.ObjectUnknown(primaryBackupTargetTypes), `null`},
		"create, Local":          {`null`, target(targetTypeLocal, 0), `{"targetType": "Local"}`},
		"create, Archival":       {`null`, target(targetTypeArchival, 7), `{"targetType": "Archival", "archivalTargetSettings": {"targetId": 7}}`},
		"not configured":         {tiered, noTarget, tiered},
		"same target":            {tiered, target(targetTypeArchival, 1491), tiered},
		"other target":           {tiered, target(targetTypeArchival, 7), `{"targetType": "Archival", "archivalTargetSettings": {"targetId": 7}}`},
		"change to Local":        {tiered, target(targetTypeLocal, 0), `{"targetType": "Local"}`},
	} {
		t.Run(name, func(t *testing.T) {
			var p models.ProtectionPolicy
			must(t, json.Unmarshal([]byte(`{"backupPolicy": {"regular": {"primaryBackupTarget": `+tt.current+`}}}`), &p))
			m := minimalModel()
			m.BackupPolicy[0].Regular[0].PrimaryBackupTarget = tt.target
			if diags := m.applyTo(context.Background(), &p); diags.HasError() {
				t.Fatal(diags)
			}
			got, err := json.Marshal(p.BackupPolicy.Regular.PrimaryBackupTarget)
			must(t, err)
			assertJSON(t, string(got), tt.want)
		})
	}
}

// Dynamic blocks are unknown until their inputs are known, and must not be reported as missing.
func TestValidateConfig_unknownBlocks(t *testing.T) {
	config := `{"name": "gold", "is_cbs_enabled": true, "backup_policy": [{"regular": [{` + incremental + `, ` + fullBackups + `, "retention": [{"unit": "Weeks", "duration": 1}], ` + archivalTarget + `}]}]}`
	for _, attribute := range []string{"is_cbs_enabled", "backup_policy", "regular", "incremental", "full_backups", "retention", "primary_backup_target", "target_type", "archival_target_settings", "target_id"} {
		t.Run(attribute, func(t *testing.T) {
			s := newServer(t)
			v, err := tftypes.Transform(s.value(config), func(p *tftypes.AttributePath, v tftypes.Value) (tftypes.Value, error) {
				if steps := p.Steps(); len(steps) > 0 && steps[len(steps)-1] == tftypes.AttributeName(attribute) {
					return tftypes.NewValue(v.Type(), tftypes.UnknownValue), nil
				}
				return v, nil
			})
			must(t, err)
			resp, err := s.ValidateResourceConfig(context.Background(), &tfprotov6.ValidateResourceConfigRequest{
				TypeName: "cohesity_" + ResourceCohesityBackupPolicy, Config: s.dynamic(v),
			})
			must(t, err)
			s.noErrors(resp.Diagnostics)
		})
	}
}

// fakeCluster behaves like a NextGen cluster running Cohesity 7.5.1, as observed on one.
type fakeCluster struct {
	t        *testing.T
	policies map[string]map[string]any
	deleted  map[string]bool
	requests []string // method and body of every change
	fail     map[string]int
	modified int
}

const policyID = "1:2:3"

func newFakeCluster(t *testing.T) (*fakeCluster, server) {
	t.Helper()
	c := &fakeCluster{t: t, policies: map[string]map[string]any{}, deleted: map[string]bool{}, fail: map[string]int{}}
	srv := httptest.NewTLSServer(c)
	t.Cleanup(srv.Close)
	cl, err := client.New(client.Config{ClusterVIP: srv.URL, ClusterUsername: "u", ClusterPassword: "p", ClusterDomain: "LOCAL", InsecureSkipVerify: true})
	must(t, err)
	s := newServerWithClient(t, cl)
	empty, err := tfprotov6.NewDynamicValue(tftypes.Object{}, tftypes.NewValue(tftypes.Object{}, map[string]tftypes.Value{}))
	must(t, err)
	resp, err := s.ConfigureProvider(context.Background(), &tfprotov6.ConfigureProviderRequest{Config: &empty})
	must(t, err)
	s.noErrors(resp.Diagnostics)
	return c, s
}

func (c *fakeCluster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	reply := func(status int, body any) {
		w.WriteHeader(status)
		if err := json.NewEncoder(w).Encode(body); err != nil {
			c.t.Error(err)
		}
	}
	reject := func(status int, message string) {
		reply(status, map[string]any{"errorCode": "KError", "message": message})
	}
	if strings.HasSuffix(r.URL.Path, "/accessTokens") {
		reply(http.StatusCreated, map[string]any{"accessToken": "token"})
		return
	}
	_, id, _ := strings.Cut(r.URL.Path, "/data-protect/policies")
	id = strings.TrimPrefix(id, "/")
	operation := r.Method
	if r.Method == http.MethodGet && id == "" {
		operation = "LIST"
	}
	if status := c.fail[operation]; status != 0 {
		reject(status, "injected failure")
		return
	}
	current, exists := c.policies[id]
	switch operation {
	case "LIST":
		list := []any{}
		for id, p := range c.policies {
			// Deleted policies are left out unless the list is filtered by ID.
			if !c.deleted[id] || r.URL.Query().Has("ids") {
				list = append(list, p)
			}
		}
		reply(http.StatusOK, map[string]any{"policies": list})
	case http.MethodGet:
		if !exists {
			reject(http.StatusNotFound, "Protection Policy Id "+id+" not found.")
			return
		}
		reply(http.StatusOK, current)
	case http.MethodDelete:
		if !exists {
			reject(http.StatusInternalServerError, "Protection Policy Id "+id+" not found.")
			return
		}
		c.delete(id)
		w.WriteHeader(http.StatusNoContent)
	case http.MethodPost, http.MethodPut:
		body, err := io.ReadAll(r.Body)
		if err != nil {
			c.t.Error(err)
		}
		c.requests = append(c.requests, r.Method+" "+string(body))
		var p map[string]any
		if err := json.Unmarshal(body, &p); err != nil {
			c.t.Error(err)
		}
		regular := p["backupPolicy"].(map[string]any)["regular"].(map[string]any)
		cbs := p["isCBSEnabled"] == true
		if _, ok := p["version"]; ok {
			c.t.Error("version must not be sent")
		}
		if regular["primaryBackupTarget"] == nil {
			reject(http.StatusInternalServerError, "In DataProtect for cloud, only CAD policies are allowed")
			return
		}
		if strings.Contains(string(body), `"dayOfWeek":[]`) {
			reject(http.StatusInternalServerError, "An internal critical error has occurred.")
			return
		}
		status := http.StatusOK
		if r.Method == http.MethodPost {
			id, status = policyID, http.StatusCreated
		} else if c.deleted[id] {
			reject(http.StatusInternalServerError, "Cannot update protection policy that has already been deleted")
			return
		} else if t := p["lastModificationTimeUsecs"]; t != nil && t != current["lastModificationTimeUsecs"] {
			reject(http.StatusInternalServerError, "Request to edit stale policy. Please retry.")
			return
		}
		p["version"] = 0
		if cbs {
			p["version"] = 1
			delete(regular, "full")
			if regular["fullBackups"] == nil {
				regular["fullBackups"] = []any{}
			}
		} else {
			regular["fullBackups"] = nil
		}
		for _, k := range []string{"isCBSEnabled", "skipIntervalMins", "dataLock"} {
			delete(p, k)
		}
		p["id"] = id
		c.store(id, p)
		reply(status, p)
	}
}

func (c *fakeCluster) store(id string, p map[string]any) {
	c.modified++
	p["lastModificationTimeUsecs"] = float64(1700000000000000 + c.modified)
	c.policies[id] = p
}

func (c *fakeCluster) delete(id string) {
	if !c.deleted[id] {
		c.policies[id]["name"] = c.policies[id]["name"].(string) + deletedPolicySuffix
		c.deleted[id] = true
	}
}

func (c *fakeCluster) lastRequest() map[string]any {
	c.t.Helper()
	if len(c.requests) == 0 {
		c.t.Fatal("no change was sent")
	}
	_, body, _ := strings.Cut(c.requests[len(c.requests)-1], " ")
	var p map[string]any
	must(c.t, json.Unmarshal([]byte(body), &p))
	return p
}

// apply plans and applies config the way Terraform does, including its check that the new
// state matches the plan. An empty config destroys the resource.
func (s server) apply(prior tftypes.Value, config string) (tftypes.Value, []*tfprotov6.Diagnostic) {
	s.t.Helper()
	null := tftypes.NewValue(s.typ, nil)
	configured, planned := null, null
	if config != "" {
		configured = s.value(config)
		planned = s.plan(prior, configured)
	}
	resp, err := s.ApplyResourceChange(context.Background(), &tfprotov6.ApplyResourceChangeRequest{
		TypeName: "cohesity_" + ResourceCohesityBackupPolicy, PriorState: s.dynamic(prior), PlannedState: s.dynamic(planned), Config: s.dynamic(configured),
	})
	must(s.t, err)
	state, err := resp.NewState.Unmarshal(s.typ)
	must(s.t, err)
	if len(resp.Diagnostics) > 0 || config == "" {
		return state, resp.Diagnostics
	}
	diffs, err := planned.Diff(state)
	must(s.t, err)
	for _, d := range diffs {
		if d.Value1 != nil && d.Value1.IsFullyKnown() {
			s.t.Errorf("inconsistent result after apply: %s", d)
		}
	}
	return state, nil
}

func (s server) mustApply(prior tftypes.Value, config string) tftypes.Value {
	s.t.Helper()
	state, diags := s.apply(prior, config)
	s.noErrors(diags)
	return state
}

func (s server) read(state tftypes.Value) (tftypes.Value, []*tfprotov6.Diagnostic) {
	s.t.Helper()
	resp, err := s.ReadResource(context.Background(), &tfprotov6.ReadResourceRequest{
		TypeName: "cohesity_" + ResourceCohesityBackupPolicy, CurrentState: s.dynamic(state),
	})
	must(s.t, err)
	v, err := resp.NewState.Unmarshal(s.typ)
	must(s.t, err)
	return v, resp.Diagnostics
}

func (s server) mustRead(state tftypes.Value) tftypes.Value {
	s.t.Helper()
	v, diags := s.read(state)
	s.noErrors(diags)
	return v
}

func (s server) importState() tftypes.Value {
	s.t.Helper()
	resp, err := s.ImportResourceState(context.Background(), &tfprotov6.ImportResourceStateRequest{TypeName: "cohesity_" + ResourceCohesityBackupPolicy, ID: policyID})
	must(s.t, err)
	s.noErrors(resp.Diagnostics)
	v, err := resp.ImportedResources[0].State.Unmarshal(s.typ)
	must(s.t, err)
	return s.mustRead(v)
}

// assertNoChange checks that neither a refresh nor a plan changes state.
func (s server) assertNoChange(state tftypes.Value, config string) {
	s.t.Helper()
	for name, got := range map[string]tftypes.Value{"refresh": s.mustRead(state), "plan": s.plan(state, s.value(config))} {
		if diffs, _ := got.Diff(state); len(diffs) > 0 {
			s.t.Errorf("%s changed: %v", name, diffs)
		}
	}
}

func (s server) assertGone(state tftypes.Value) {
	s.t.Helper()
	if got := s.mustRead(state); !got.IsNull() {
		s.t.Errorf("state = %s, want the policy removed", got)
	}
}

func hasError(diags []*tfprotov6.Diagnostic, text string) bool {
	for _, d := range diags {
		if strings.Contains(d.Summary+": "+d.Detail, text) {
			return true
		}
	}
	return false
}

const (
	crudRetention = `"retention": [{"unit": "Weeks", "duration": 1}]`
	crudConfig    = `{"name": "gold", "backup_policy": [{"regular": [{` + incremental + `, ` + crudRetention + `, ` + archivalTarget + `}]}]}`
	cbsConfig     = `{"name": "gold", "is_cbs_enabled": true, "backup_policy": [{"regular": [{` + incremental + `, ` + fullBackups + `, ` + crudRetention + `, ` + archivalTarget + `}]}]}`
)

func TestCRUD_lifecycle(t *testing.T) {
	c, s := newFakeCluster(t)
	null := tftypes.NewValue(s.typ, nil)

	state := s.mustApply(null, crudConfig)
	if got := model(t, state); got.ID != str(policyID) || got.Version != num(0) || got.LastModificationTimeUsecs != num(1700000000000001) {
		t.Errorf("computed attributes = %s, %s, %s", got.ID, got.Version, got.LastModificationTimeUsecs)
	}
	s.assertNoChange(state, crudConfig)

	longer := edit(t, crudConfig, `"duration": 1`, `"duration": 2`)
	state = s.mustApply(state, longer)
	if got := model(t, state).LastModificationTimeUsecs; got != num(1700000000000002) {
		t.Errorf("last_modification_time_usecs = %s, want the new one", got)
	}
	s.assertNoChange(state, longer)

	imported := s.importState()
	if !imported.Equal(state) {
		diffs, _ := imported.Diff(state)
		t.Errorf("imported state differs: %v", diffs)
	}

	s.mustApply(state, "")
	if !c.deleted[policyID] {
		t.Error("the policy was not deleted")
	}
	s.assertGone(state)
}

// Attributes that the cluster does not return must keep their value after apply.
func TestCRUD_attributesNotReturned(t *testing.T) {
	_, s := newFakeCluster(t)
	config := edit(t, crudConfig, `"name": "gold"`, `"name": "gold", "is_cbs_enabled": true, "skip_interval_mins": 30, "data_lock": "Compliance"`)
	state := s.mustApply(tftypes.NewValue(s.typ, nil), config)
	s.assertNoChange(state, config)
	if got := model(t, s.mustApply(state, crudConfig)); !got.SkipIntervalMins.IsNull() || !got.DataLock.IsNull() || !got.IsCBSEnabled.IsNull() {
		t.Errorf("got %+v, want the removed attributes to be null", got)
	}
}

func TestCRUD_calendarBasedScheduling(t *testing.T) {
	c, s := newFakeCluster(t)
	state := s.mustApply(tftypes.NewValue(s.typ, nil), cbsConfig)
	s.assertNoChange(state, cbsConfig)
	s.assertNoChange(s.importState(), cbsConfig)

	// Only full_backups: regular.retention has to go.
	only := edit(t, cbsConfig, incremental+`, `, ``, crudRetention+`, `, ``)
	s.assertNoChange(s.mustApply(state, only), only)

	for name, tt := range map[string]struct {
		edits []string
		want  any
	}{
		"is_cbs_enabled removed":  {[]string{`"is_cbs_enabled": true, `, ``}, true},
		"is_cbs_enabled = false":  {[]string{`"is_cbs_enabled": true`, `"is_cbs_enabled": false`}, false},
		"other attribute changed": {[]string{`"duration": 1`, `"duration": 5`}, true},
	} {
		t.Run(name, func(t *testing.T) {
			state := s.mustApply(tftypes.NewValue(s.typ, nil), cbsConfig)
			config := edit(t, cbsConfig, append([]string{fullBackups + `, `, ``}, tt.edits...)...)
			s.assertNoChange(s.mustApply(state, config), config)
			if got := c.lastRequest()["isCBSEnabled"]; got != tt.want {
				t.Errorf("isCBSEnabled = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCRUD_primaryBackupTarget(t *testing.T) {
	c, s := newFakeCluster(t)
	null := tftypes.NewValue(s.typ, nil)
	unset := edit(t, crudConfig, `, `+archivalTarget, ``)
	if state, diags := s.apply(null, unset); !hasError(diags, "only CAD policies are allowed") || !state.IsNull() {
		t.Errorf("state = %s, diagnostics = %v, want the cluster's error and no state", state, diags)
	}

	state := s.mustApply(null, crudConfig)
	// Removing the attribute keeps the target, and so does a later update.
	s.assertNoChange(state, unset)
	shorter := edit(t, unset, `"unit": "Weeks"`, `"unit": "Days"`)
	state = s.mustApply(state, shorter)
	if got := model(t, state).BackupPolicy[0].Regular[0].PrimaryBackupTarget; !got.Equal(target(targetTypeArchival, 1491)) {
		t.Errorf("primary_backup_target = %s, want it kept", got)
	}

	s.mustApply(state, edit(t, crudConfig, `1491`, `1492`))
	got := c.lastRequest()["backupPolicy"].(map[string]any)["regular"].(map[string]any)["primaryBackupTarget"].(map[string]any)["archivalTargetSettings"].(map[string]any)["targetId"]
	if got != 1492.0 {
		t.Errorf("targetId = %v, want 1492", got)
	}
}

// v2.1.4 state has no primary_backup_target. The one on the cluster must appear without a
// planned change, and survive an update.
func TestCRUD_upgradeFromSDKv2(t *testing.T) {
	c, s := newFakeCluster(t)
	unset := edit(t, crudConfig, `, `+archivalTarget, ``)
	s.mustApply(tftypes.NewValue(s.typ, nil), crudConfig)

	const none = `"data_lock_config": []`
	const schedules = `"hour_schedule": [], "minute_schedule": [], "month_schedule": [], "week_schedule": [], "year_schedule": []`
	state := s.mustRead(s.upgrade(`{"id": "` + policyID + `", "name": "gold", "description": "", "data_lock": "", "version": 1, "is_cbs_enabled": false,
		"last_modification_time_usecs": 0, "skip_interval_mins": 0, "enable_smart_local_retention_adjustment": false, "retry_options": [],
		"backup_policy": [{"bmr": [], "cdp": [], "log": [], "storage_array_snapshot": [], "run_timeouts": [], "regular": [{"full": [], "full_backups": [],
			"incremental": [{"unit": "Days", "day_schedule": [{"frequency": 1}], ` + schedules + `}],
			"retention": [{"unit": "Weeks", "duration": 1, ` + none + `}]}]}]}`))
	s.assertNoChange(state, unset)
	s.mustApply(state, edit(t, unset, `"unit": "Weeks"`, `"unit": "Days"`))
	if regular := c.lastRequest()["backupPolicy"].(map[string]any)["regular"].(map[string]any); regular["primaryBackupTarget"] == nil {
		t.Error("the update dropped the primary backup target")
	}
}

func TestCRUD_deletedOutsideTerraform(t *testing.T) {
	c, s := newFakeCluster(t)
	null := tftypes.NewValue(s.typ, nil)
	state := s.mustApply(null, crudConfig)
	c.delete(policyID)
	s.assertGone(state)
	if _, diags := s.apply(state, edit(t, crudConfig, `"duration": 1`, `"duration": 2`)); !hasError(diags, "no longer exists") {
		t.Errorf("update: diagnostics = %v", diags)
	}
	s.mustApply(state, "")

	delete(c.policies, policyID) // never existed, or purged
	s.assertGone(state)
	s.mustApply(state, "")
}

func TestCRUD_nameEndsInDeletedSuffix(t *testing.T) {
	c, s := newFakeCluster(t)
	config := edit(t, crudConfig, `"gold"`, `"gold_DELETED"`)
	state := s.mustApply(tftypes.NewValue(s.typ, nil), config)
	s.assertNoChange(state, config)
	c.fail["LIST"] = http.StatusForbidden
	if got, diags := s.read(state); !hasError(diags, BackupPolicyErrRead) || got.IsNull() {
		t.Errorf("state = %s, diagnostics = %v, want an error and the state kept", got, diags)
	}
}

func TestCRUD_errors(t *testing.T) {
	longer := edit(t, crudConfig, `"duration": 1`, `"duration": 2`)
	for name, tt := range map[string]struct {
		fail string
		run  func(server, tftypes.Value) []*tfprotov6.Diagnostic
		want string
	}{
		"create": {http.MethodPost, func(s server, _ tftypes.Value) []*tfprotov6.Diagnostic {
			_, d := s.apply(tftypes.NewValue(s.typ, nil), crudConfig)
			return d
		}, BackupPolicyErrCreate},
		"read":                 {http.MethodGet, func(s server, v tftypes.Value) []*tfprotov6.Diagnostic { _, d := s.read(v); return d }, BackupPolicyErrRead},
		"update":               {http.MethodPut, func(s server, v tftypes.Value) []*tfprotov6.Diagnostic { _, d := s.apply(v, longer); return d }, BackupPolicyErrUpdate},
		"read before update":   {http.MethodGet, func(s server, v tftypes.Value) []*tfprotov6.Diagnostic { _, d := s.apply(v, longer); return d }, BackupPolicyErrUpdate},
		"delete of a used one": {http.MethodDelete, func(s server, v tftypes.Value) []*tfprotov6.Diagnostic { _, d := s.apply(v, ""); return d }, BackupPolicyErrDelete},
	} {
		t.Run(name, func(t *testing.T) {
			c, s := newFakeCluster(t)
			state := s.mustApply(tftypes.NewValue(s.typ, nil), crudConfig)
			c.fail[tt.fail] = http.StatusBadRequest
			if diags := tt.run(s, state); !hasError(diags, tt.want) || !hasError(diags, "injected failure") {
				t.Errorf("diagnostics = %v, want %q with the cluster's message", diags, tt.want)
			}
		})
	}
}

func TestCRUD_monthScheduleWithoutDayOfWeek(t *testing.T) {
	_, s := newFakeCluster(t)
	for _, month := range []string{`"day_of_month": 18`, `"day_of_month": 18, "day_of_week": []`, `"week_of_month": "Last"`} {
		config := edit(t, crudConfig, `"unit": "Days", "day_schedule": [{"frequency": 1}]`, `"unit": "Months", "month_schedule": [{`+month+`}]`)
		s.assertNoChange(s.mustApply(tftypes.NewValue(s.typ, nil), config), config)
	}
}

package syslogserver_test

import (
	"context"
	"math/big"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/cohesity/terraform-provider-cohesity/internal/provider"
	"github.com/cohesity/terraform-provider-cohesity/internal/resources/syslogserver"
)

func TestValidateConfig(t *testing.T) {
	tests := []struct {
		name     string
		protocol string
		tls      any // nil, bool or tftypes.UnknownValue
		ca       any // nil or string
		wantErr  string
	}{
		{"tcp defaults to TLS, no CA", syslogserver.ProtocolTCP, nil, nil, syslogserver.SyslogServerErrTLSWithoutCA},
		{"tcp TLS, no CA", syslogserver.ProtocolTCP, true, nil, syslogserver.SyslogServerErrTLSWithoutCA},
		{"tcp TLS with CA", syslogserver.ProtocolTCP, true, "pem", ""},
		{"tcp without TLS", syslogserver.ProtocolTCP, false, nil, ""},
		{"tcp TLS unknown", syslogserver.ProtocolTCP, tftypes.UnknownValue, nil, ""},
		{"udp", syslogserver.ProtocolUDP, nil, nil, ""},
		{"udp with TLS", syslogserver.ProtocolUDP, true, nil, syslogserver.SyslogServerErrUDPWithTLS},
	}
	ctx := context.Background()
	r := syslogserver.NewResource().(resource.ResourceWithValidateConfig)
	var sr resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sr)
	objType := sr.Schema.Type().TerraformType(ctx).(tftypes.Object)

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			vals := map[string]tftypes.Value{}
			for name, typ := range objType.AttributeTypes {
				vals[name] = tftypes.NewValue(typ, nil)
			}
			vals[syslogserver.SyslogServerFieldProtocol] = tftypes.NewValue(tftypes.String, tt.protocol)
			vals[syslogserver.SyslogServerFieldTLSEnabled] = tftypes.NewValue(tftypes.Bool, tt.tls)
			vals[syslogserver.SyslogServerFieldCACertificate] = tftypes.NewValue(tftypes.String, tt.ca)

			var resp resource.ValidateConfigResponse
			r.ValidateConfig(ctx, resource.ValidateConfigRequest{
				Config: tfsdk.Config{Schema: sr.Schema, Raw: tftypes.NewValue(objType, vals)},
			}, &resp)

			var got string
			if errs := resp.Diagnostics.Errors(); len(errs) > 0 {
				got = errs[0].Summary()
			}
			if got != tt.wantErr {
				t.Errorf("error = %q, want %q", got, tt.wantErr)
			}
		})
	}
}

// legacyState is the state the SDKv2 provider (v2.1.4) writes for this resource.
const legacyState = `{
  "id": "12",
  "name": "syslog",
  "ip_address": "192.0.2.10",
  "port": 514,
  "protocol": "tcp",
  "is_enabled": true,
  "ca_certificate": "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n",
  "program_names": ["sshd", "cluster_audit"]
}`

func TestUpgradeResourceState_fromSDKv2(t *testing.T) {
	ctx := context.Background()
	srv, err := providerserver.NewProtocol6WithError(provider.New("test")())()
	if err != nil {
		t.Fatal(err)
	}

	resp, err := srv.UpgradeResourceState(ctx, &tfprotov6.UpgradeResourceStateRequest{
		TypeName: "cohesity_syslog_server",
		Version:  0,
		RawState: &tfprotov6.RawState{JSON: []byte(legacyState)},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range resp.Diagnostics {
		t.Fatalf("diagnostic: %s: %s", d.Summary, d.Detail)
	}

	schemaResp, err := srv.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	typ := schemaResp.ResourceSchemas["cohesity_syslog_server"].ValueType()
	val, err := resp.UpgradedState.Unmarshal(typ)
	if err != nil {
		t.Fatal(err)
	}
	var attrs map[string]tftypes.Value
	if err := val.As(&attrs); err != nil {
		t.Fatal(err)
	}

	wantStrings := map[string]string{
		"id": "12", "name": "syslog", "ip_address": "192.0.2.10", "protocol": "tcp",
		"ca_certificate": "-----BEGIN CERTIFICATE-----\nMIIB\n-----END CERTIFICATE-----\n",
	}
	for k, want := range wantStrings {
		var got string
		if err := attrs[k].As(&got); err != nil || got != want {
			t.Errorf("%s = %q (err %v), want %q", k, got, err, want)
		}
	}
	var port big.Float
	if err := attrs["port"].As(&port); err != nil || port.String() != "514" {
		t.Errorf("port = %s (err %v), want 514", port.String(), err)
	}
	var enabled bool
	if err := attrs["is_enabled"].As(&enabled); err != nil || !enabled {
		t.Errorf("is_enabled = %v (err %v), want true", enabled, err)
	}
	var programs []tftypes.Value
	if err := attrs["program_names"].As(&programs); err != nil || len(programs) != 2 {
		t.Errorf("program_names = %v (err %v), want 2 elements", programs, err)
	}
	if !attrs["tls_enabled"].IsNull() {
		t.Errorf("tls_enabled = %v, want null until the first refresh", attrs["tls_enabled"])
	}
}

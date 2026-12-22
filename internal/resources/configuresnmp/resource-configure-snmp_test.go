package configuresnmp

import (
	"context"
	"slices"
	"testing"

	"github.com/cohesity/go-sdk/v2/models"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func str(s string) types.String { return types.StringValue(s) }

func nullUser() ConfigureSNMPUser {
	return ConfigureSNMPUser{
		UserName:     types.StringNull(),
		AuthProtocol: types.StringNull(),
		AuthPassword: types.StringNull(),
		PrivProtocol: types.StringNull(),
		PrivPassword: types.StringNull(),
	}
}

func TestUserToAPI(t *testing.T) {
	v3Full := nullUser()
	v3Full.UserName = str("ops")
	v3Full.AuthProtocol, v3Full.AuthPassword = str("SHA256"), str("a-secret")
	v3Full.PrivProtocol, v3Full.PrivPassword = str("AES256"), str("p-secret")

	v3PrivOnly := nullUser()
	v3PrivOnly.PrivProtocol, v3PrivOnly.PrivPassword = str("AES"), str("p-secret")

	v3AuthOnly := nullUser()
	v3AuthOnly.AuthProtocol, v3AuthOnly.AuthPassword = str("MD5"), str("a-secret")

	tests := []struct {
		name                       string
		user                       ConfigureSNMPUser
		version                    string
		wantName, wantLevel        string
		wantAuth, wantPriv         string
		wantAuthPass, wantPrivPass bool
	}{
		{"v2c default", nullUser(), SnmpVersionV2C, "cohesityV2Public", "kAuthPriv", "kAuthMD5", "kPrivDES", false, false},
		{"v2c ignores v3 settings", v3Full, SnmpVersionV2C, "ops", "kAuthPriv", "kAuthMD5", "kPrivDES", false, false},
		{"v3 default", nullUser(), SnmpVersionV3, "cohesityV3Public", "kNoAuthNoPriv", "", "", false, false},
		{"v3 auth and priv", v3Full, SnmpVersionV3, "ops", "kAuthPriv", "kAuthSHA256", "kPrivAES256", true, true},
		{"v3 auth only", v3AuthOnly, SnmpVersionV3, "cohesityV3Public", "kAuthNoPriv", "kAuthMD5", "", true, false},
		{"v3 priv without auth is not sent", v3PrivOnly, SnmpVersionV3, "cohesityV3Public", "kNoAuthNoPriv", "", "", false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := tt.user.toAPI(tt.version)
			if deref(got.UserName) != tt.wantName || deref(got.SecurityLevel) != tt.wantLevel ||
				deref(got.AuthProtocol) != tt.wantAuth || deref(got.PrivProtocol) != tt.wantPriv {
				t.Errorf("got name=%q level=%q auth=%q priv=%q", deref(got.UserName), deref(got.SecurityLevel),
					deref(got.AuthProtocol), deref(got.PrivProtocol))
			}
			if (got.AuthPassword != nil) != tt.wantAuthPass || (got.PrivPassword != nil) != tt.wantPrivPass {
				t.Errorf("passwords sent: auth=%v priv=%v", got.AuthPassword != nil, got.PrivPassword != nil)
			}
		})
	}
}

func TestToAPI_alwaysSendsTrapUser(t *testing.T) {
	m := ConfigureSNMPModel{
		Server: str("192.0.2.1"), AgentPort: types.Int64Value(161), TrapPort: types.Int64Value(162),
		SnmpVersion: str(SnmpVersionV3),
	}
	got := m.toAPI(operationDisable)
	if got.TrapUser == nil || deref(got.TrapUser.UserName) != "cohesityV3Public" {
		t.Fatalf("trap user = %+v, want the V3 default", got.TrapUser)
	}
	if got.ReadUser != nil || got.WriteUser != nil {
		t.Errorf("read/write users sent without blocks: %+v %+v", got.ReadUser, got.WriteUser)
	}
	if deref(got.Version) != "kSnmpV3" || deref(got.Operation) != operationDisable || *got.AgentPort != 161 {
		t.Errorf("got version=%q operation=%q agentPort=%d", deref(got.Version), deref(got.Operation), *got.AgentPort)
	}
}

func TestMergeUser(t *testing.T) {
	sent := nullUser()
	sent.UserName = str("ops")
	sent.AuthProtocol, sent.AuthPassword = str("SHA"), str("a-secret")
	sent.PrivProtocol, sent.PrivPassword = str("AES"), str("p-secret")

	api := &models.SnmpUser{UserName: strPtr("ops"), AuthProtocol: strPtr("kAuthSHA"), PrivProtocol: strPtr("kPrivAES")}
	got := mergeUser(&sent, api, SnmpVersionV3)
	if got.AuthProtocol.ValueString() != "SHA" || got.PrivProtocol.ValueString() != "AES" || got.AuthPassword.ValueString() != "a-secret" {
		t.Errorf("unchanged user: got %+v", got)
	}

	api.AuthProtocol = strPtr("kAuthSHA512")
	got = mergeUser(&sent, api, SnmpVersionV3)
	if got.AuthProtocol.ValueString() != "SHA512" {
		t.Errorf("drifted auth protocol = %s, want SHA512", got.AuthProtocol)
	}

	privOnly := nullUser()
	privOnly.PrivProtocol = str("AES")
	got = mergeUser(&privOnly, &models.SnmpUser{UserName: strPtr("cohesityV3Public")}, SnmpVersionV3)
	if got.PrivProtocol.ValueString() != "AES" {
		t.Errorf("priv_protocol that was never sent should be kept, got %s", got.PrivProtocol)
	}

	legacy := ConfigureSNMPUser{UserName: str("cohesityV2Public"), AuthProtocol: str(""), AuthPassword: str(""), PrivProtocol: str(""), PrivPassword: str("")}
	got = mergeUser(&legacy, &models.SnmpUser{UserName: strPtr("cohesityV2Public"), SecurityLevel: strPtr("kAuthPriv")}, SnmpVersionV2C)
	if !got.AuthProtocol.IsNull() || !got.AuthPassword.IsNull() || !got.PrivProtocol.IsNull() || !got.PrivPassword.IsNull() {
		t.Errorf("v2.1.4 empty strings should become null, got %+v", got)
	}

	got = mergeUser(nil, &models.SnmpUser{UserName: strPtr("ops"), AuthProtocol: strPtr("kAuthMD5")}, SnmpVersionV3)
	if got.AuthProtocol.ValueString() != "MD5" || !got.PrivProtocol.IsNull() || !got.AuthPassword.IsNull() {
		t.Errorf("imported user = %+v", got)
	}
}

func TestFromAPI_tracksOnlyDeclaredUsersExceptOnImport(t *testing.T) {
	api := &models.SnmpConfig{
		Server: strPtr("192.0.2.1"), Version: strPtr("kSnmpV2"),
		ReadUser: &models.SnmpUser{UserName: strPtr("public")},
		TrapUser: &models.SnmpUser{UserName: strPtr("cohesityV2Public")},
	}
	m := ConfigureSNMPModel{Server: str("192.0.2.1"), ReadUser: []ConfigureSNMPUser{nullUser()}}
	m.fromAPI(api)
	if len(m.ReadUser) != 1 || m.ReadUser[0].UserName.ValueString() != "public" || m.TrapUser != nil {
		t.Errorf("declared only read_user: got read=%v trap=%v", m.ReadUser, m.TrapUser)
	}

	imported := ConfigureSNMPModel{Server: types.StringNull()}
	imported.fromAPI(api)
	if len(imported.ReadUser) != 1 || len(imported.TrapUser) != 1 || imported.WriteUser != nil {
		t.Errorf("import: got read=%v write=%v trap=%v", imported.ReadUser, imported.WriteUser, imported.TrapUser)
	}
	if imported.SnmpVersion.ValueString() != SnmpVersionV2C {
		t.Errorf("version = %s, want V2C", imported.SnmpVersion)
	}
}

func TestEnabled(t *testing.T) {
	tests := []struct {
		name string
		cfg  *models.SnmpConfig
		want bool
	}{
		{"nil", nil, false},
		{"never configured (null decodes to empty)", &models.SnmpConfig{}, false},
		{"disabled", &models.SnmpConfig{Server: strPtr("192.0.2.1"), Operation: strPtr(operationDisable)}, false},
		{"enabled", &models.SnmpConfig{Server: strPtr("192.0.2.1"), Operation: strPtr(operationEnable)}, true},
		{"no operation reported", &models.SnmpConfig{Server: strPtr("192.0.2.1")}, true},
	}
	for _, tt := range tests {
		if got := enabled(tt.cfg); got != tt.want {
			t.Errorf("%s: enabled = %v, want %v", tt.name, got, tt.want)
		}
	}
}

// validate runs ValidateConfig on a configuration built from the given attribute values;
// attributes not given are null.
func validate(t *testing.T, attrs map[string]tftypes.Value) diag.Diagnostics {
	t.Helper()
	ctx := context.Background()
	r := NewResource().(*configureSNMPResource)
	var sr resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sr)
	objType := sr.Schema.Type().TerraformType(ctx).(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, typ := range objType.AttributeTypes {
		if v, ok := attrs[name]; ok {
			vals[name] = v
		} else {
			vals[name] = tftypes.NewValue(typ, nil)
		}
	}
	var resp resource.ValidateConfigResponse
	r.ValidateConfig(ctx, resource.ValidateConfigRequest{
		Config: tfsdk.Config{Schema: sr.Schema, Raw: tftypes.NewValue(objType, vals)},
	}, &resp)
	return resp.Diagnostics
}

func userBlockValue(t *testing.T, user map[string]string) tftypes.Value {
	t.Helper()
	ctx := context.Background()
	var sr resource.SchemaResponse
	NewResource().Schema(ctx, resource.SchemaRequest{}, &sr)
	listType := sr.Schema.Type().TerraformType(ctx).(tftypes.Object).AttributeTypes[ConfigureSNMPFieldReadUser].(tftypes.List)
	objType := listType.ElementType.(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name := range objType.AttributeTypes {
		if v, ok := user[name]; ok {
			vals[name] = tftypes.NewValue(tftypes.String, v)
		} else {
			vals[name] = tftypes.NewValue(tftypes.String, nil)
		}
	}
	return tftypes.NewValue(listType, []tftypes.Value{tftypes.NewValue(objType, vals)})
}

func warnings(d diag.Diagnostics) []string {
	var out []string
	for _, w := range d.Warnings() {
		out = append(out, w.Summary())
	}
	return out
}

func TestValidateConfig(t *testing.T) {
	v3 := tftypes.NewValue(tftypes.String, SnmpVersionV3)
	tests := []struct {
		name  string
		attrs func(t *testing.T) map[string]tftypes.Value
		want  []string
	}{
		{"no users", func(*testing.T) map[string]tftypes.Value { return nil },
			[]string{ConfigureSNMPWarnNoReadWriteUser}},
		{"trap user only", func(t *testing.T) map[string]tftypes.Value {
			return map[string]tftypes.Value{ConfigureSNMPFieldTrapUser: userBlockValue(t, map[string]string{"user_name": "t"})}
		}, []string{ConfigureSNMPWarnNoReadWriteUser}},
		{"v2c read user", func(t *testing.T) map[string]tftypes.Value {
			return map[string]tftypes.Value{ConfigureSNMPFieldReadUser: userBlockValue(t, map[string]string{"user_name": "r"})}
		}, nil},
		{"v2c with security settings", func(t *testing.T) map[string]tftypes.Value {
			return map[string]tftypes.Value{ConfigureSNMPFieldReadUser: userBlockValue(t, map[string]string{"auth_protocol": "SHA"})}
		}, []string{ConfigureSNMPWarnV2CSecurity}},
		{"v3 priv without auth", func(t *testing.T) map[string]tftypes.Value {
			return map[string]tftypes.Value{
				ConfigureSNMPFieldSnmpVersion: v3,
				ConfigureSNMPFieldWriteUser:   userBlockValue(t, map[string]string{"priv_protocol": "AES"}),
			}
		}, []string{ConfigureSNMPWarnPrivWithoutAuth}},
		{"unknown dynamic block", func(t *testing.T) map[string]tftypes.Value {
			typ := userBlockValue(t, nil).Type()
			return map[string]tftypes.Value{ConfigureSNMPFieldReadUser: tftypes.NewValue(typ, tftypes.UnknownValue)}
		}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			d := validate(t, tt.attrs(t))
			if d.HasError() {
				t.Fatalf("errors: %v", d.Errors())
			}
			if got := warnings(d); !slices.Equal(got, tt.want) {
				t.Errorf("warnings = %q, want %q", got, tt.want)
			}
		})
	}
}

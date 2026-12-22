package snmp

import (
	"testing"

	"github.com/cohesity/go-sdk/v2/models"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func str(s string) types.String { return types.StringValue(s) }

func nullUser() userModel {
	return userModel{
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
		user                       userModel
		version                    string
		wantName, wantLevel        string
		wantAuth, wantPriv         string
		wantAuthPass, wantPrivPass bool
	}{
		{"v2c default", nullUser(), versionV2C, "cohesityV2Public", "kAuthPriv", "kAuthMD5", "kPrivDES", false, false},
		{"v2c ignores v3 settings", v3Full, versionV2C, "ops", "kAuthPriv", "kAuthMD5", "kPrivDES", false, false},
		{"v3 default", nullUser(), versionV3, "cohesityV3Public", "kNoAuthNoPriv", "", "", false, false},
		{"v3 auth and priv", v3Full, versionV3, "ops", "kAuthPriv", "kAuthSHA256", "kPrivAES256", true, true},
		{"v3 auth only", v3AuthOnly, versionV3, "cohesityV3Public", "kAuthNoPriv", "kAuthMD5", "", true, false},
		{"v3 priv without auth is not sent", v3PrivOnly, versionV3, "cohesityV3Public", "kNoAuthNoPriv", "", "", false, false},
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
	m := snmpModel{
		Server: str("192.0.2.1"), AgentPort: types.Int64Value(161), TrapPort: types.Int64Value(162),
		SnmpVersion: str(versionV3),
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
	got := mergeUser(&sent, api, versionV3)
	if got.AuthProtocol.ValueString() != "SHA" || got.PrivProtocol.ValueString() != "AES" || got.AuthPassword.ValueString() != "a-secret" {
		t.Errorf("unchanged user: got %+v", got)
	}

	api.AuthProtocol = strPtr("kAuthSHA512")
	got = mergeUser(&sent, api, versionV3)
	if got.AuthProtocol.ValueString() != "SHA512" {
		t.Errorf("drifted auth protocol = %s, want SHA512", got.AuthProtocol)
	}

	privOnly := nullUser()
	privOnly.PrivProtocol = str("AES")
	got = mergeUser(&privOnly, &models.SnmpUser{UserName: strPtr("cohesityV3Public")}, versionV3)
	if got.PrivProtocol.ValueString() != "AES" {
		t.Errorf("priv_protocol that was never sent should be kept, got %s", got.PrivProtocol)
	}

	legacy := userModel{UserName: str("cohesityV2Public"), AuthProtocol: str(""), AuthPassword: str(""), PrivProtocol: str(""), PrivPassword: str("")}
	got = mergeUser(&legacy, &models.SnmpUser{UserName: strPtr("cohesityV2Public"), SecurityLevel: strPtr("kAuthPriv")}, versionV2C)
	if !got.AuthProtocol.IsNull() || !got.AuthPassword.IsNull() || !got.PrivProtocol.IsNull() || !got.PrivPassword.IsNull() {
		t.Errorf("v2.1.4 empty strings should become null, got %+v", got)
	}

	got = mergeUser(nil, &models.SnmpUser{UserName: strPtr("ops"), AuthProtocol: strPtr("kAuthMD5")}, versionV3)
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
	m := snmpModel{Server: str("192.0.2.1"), ReadUser: []userModel{nullUser()}}
	m.fromAPI(api)
	if len(m.ReadUser) != 1 || m.ReadUser[0].UserName.ValueString() != "public" || m.TrapUser != nil {
		t.Errorf("declared only read_user: got read=%v trap=%v", m.ReadUser, m.TrapUser)
	}

	imported := snmpModel{Server: types.StringNull()}
	imported.fromAPI(api)
	if len(imported.ReadUser) != 1 || len(imported.TrapUser) != 1 || imported.WriteUser != nil {
		t.Errorf("import: got read=%v write=%v trap=%v", imported.ReadUser, imported.WriteUser, imported.TrapUser)
	}
	if imported.SnmpVersion.ValueString() != versionV2C {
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

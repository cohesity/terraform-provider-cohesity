package configuresmtp

import (
	"testing"

	"github.com/cohesity/go-sdk/v2/models"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestConfigured(t *testing.T) {
	if configured(nil) || configured(&models.SMTPConfiguration{}) {
		t.Error("an empty configuration (the cluster answers null) must count as not configured")
	}
	if !configured(&models.SMTPConfiguration{Hostname: "smtp.example.com", Port: 25}) {
		t.Error("a configuration with a hostname must count as configured")
	}
}

func TestToAPI_isActive(t *testing.T) {
	m := ConfigureSMTPModel{SMTPServer: types.StringValue("smtp.example.com"), Port: types.Int64Value(25), IsActive: types.BoolUnknown()}
	if got := m.toAPI().IsActive; got != nil {
		t.Errorf("unknown is_active sent as %v, want omitted so the cluster chooses", *got)
	}
	m.IsActive = types.BoolValue(false)
	if got := m.toAPI().IsActive; got == nil || *got {
		t.Errorf("is_active = false sent as %v", got)
	}
}

func TestFromAPI(t *testing.T) {
	sender := "noreply@example.com"
	m := ConfigureSMTPModel{Password: types.StringValue(""), Username: types.StringValue("stale")}
	m.fromAPI(&models.SMTPConfiguration{Hostname: "smtp.example.com", Port: 587, SenderEmailAddress: &sender})

	if m.SMTPServer.ValueString() != "smtp.example.com" || m.Port.ValueInt64() != 587 || m.SenderEmailAddress.ValueString() != sender {
		t.Errorf("got %+v", m)
	}
	if !m.Username.IsNull() {
		t.Errorf("username = %s, want null when the cluster has none", m.Username)
	}
	if !m.Password.IsNull() {
		t.Errorf("password = %s, want the v2.1.4 empty string to become null", m.Password)
	}
	if m.UseSSL.IsNull() || m.UseSSL.ValueBool() {
		t.Errorf("use_ssl = %s, want false when the cluster omits it", m.UseSSL)
	}
	if !m.IsActive.ValueBool() {
		t.Errorf("is_active = %s, want true when the cluster omits it", m.IsActive)
	}

	empty, inactive := "", false
	m.Password = types.StringValue("kept")
	m.fromAPI(&models.SMTPConfiguration{Hostname: "smtp.example.com", Port: 587, Username: &empty, IsActive: &inactive})
	if !m.Username.IsNull() {
		t.Errorf("username = %s, want the empty username v2.1.4 stores on the cluster to read as null", m.Username)
	}
	if m.Password.ValueString() != "kept" {
		t.Error("the password is never returned by the cluster and must be kept")
	}
	if m.IsActive.ValueBool() {
		t.Error("is_active = true, want false as returned")
	}
}

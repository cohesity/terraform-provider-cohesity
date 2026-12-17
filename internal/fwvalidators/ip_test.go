package fwvalidators

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestIPAddress(t *testing.T) {
	for _, tc := range []struct {
		value   types.String
		wantErr bool
	}{
		{types.StringValue("10.0.0.1"), false},
		{types.StringValue("2001:db8::1"), false},
		{types.StringNull(), false},
		{types.StringUnknown(), false},
		{types.StringValue("0.0.0.0"), false},
		{types.StringValue("10.0.0"), true},
		{types.StringValue("host.example.com"), true},
		{types.StringValue(""), true},
	} {
		resp := &validator.StringResponse{}
		IPAddress().ValidateString(context.Background(), validator.StringRequest{Path: path.Root("ip"), ConfigValue: tc.value}, resp)
		if got := resp.Diagnostics.HasError(); got != tc.wantErr {
			t.Errorf("%s: error = %v, want %v", tc.value, got, tc.wantErr)
		}
	}
}

package fwvalidators

import (
	"context"
	"net/netip"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// IPAddress validates that a string is an IPv4 or IPv6 address.
func IPAddress() validator.String {
	return ipAddressValidator{}
}

type ipAddressValidator struct{}

func (ipAddressValidator) Description(context.Context) string {
	return "value must be a valid IPv4 or IPv6 address"
}

func (v ipAddressValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v ipAddressValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if _, err := netip.ParseAddr(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid IP address",
			"Expected an IPv4 or IPv6 address, got: "+req.ConfigValue.ValueString())
	}
}

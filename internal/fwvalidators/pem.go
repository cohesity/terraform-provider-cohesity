package fwvalidators

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
)

// PEMCertificates validates that a string is a bundle of one or more PEM-encoded certificates.
func PEMCertificates() validator.String {
	return pemCertificatesValidator{}
}

type pemCertificatesValidator struct{}

func (pemCertificatesValidator) Description(context.Context) string {
	return "value must contain one or more PEM-encoded certificates"
}

func (v pemCertificatesValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v pemCertificatesValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	// The value is never echoed: a mistakenly pasted private key must not end up in the output.
	if _, err := client.ParseCACertificates(req.ConfigValue.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid PEM certificate", err.Error())
	}
}

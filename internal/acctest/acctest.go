// Package acctest holds shared helpers for acceptance tests. Tests run only with
// TF_ACC=1 and read the cluster connection from environment variables:
//
//	COHESITY_IP, COHESITY_USERNAME, COHESITY_PASSWORD   (required)
//	COHESITY_DOMAIN                                      (optional, default LOCAL)
//	COHESITY_CA_CERT_FILE or COHESITY_INSECURE_SKIP_VERIFY=true
//	COHESITY_TLS_SERVER_NAME                             (optional)
package acctest

import (
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
	"github.com/cohesity/terraform-provider-cohesity/internal/provider"
)

// LastSDKv2Version is the last published release built on terraform-plugin-sdk/v2.
// State written by it must plan cleanly with the Framework provider.
const LastSDKv2Version = "2.1.4"

// ProtoV6ProviderFactories serves the Framework provider under test.
var ProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"cohesity": providerserver.NewProtocol6WithError(provider.New("test")()),
}

func init() {
	// Register the provider under test as cohesity/cohesity, the address that
	// state written by published releases refers to.
	if os.Getenv(resource.EnvTfAccProviderNamespace) == "" {
		_ = os.Setenv(resource.EnvTfAccProviderNamespace, "cohesity")
	}
}

// PreCheck fails the test if the cluster connection is not configured.
func PreCheck(t *testing.T) {
	t.Helper()
	for _, env := range []string{"COHESITY_IP", "COHESITY_USERNAME", "COHESITY_PASSWORD"} {
		if os.Getenv(env) == "" {
			t.Fatalf("%s must be set for acceptance tests", env)
		}
	}
}

// ProviderConfig returns a provider block for the Framework provider. Credentials
// are read by the provider from the COHESITY_* environment variables.
func ProviderConfig() string {
	var b strings.Builder
	b.WriteString("provider \"cohesity\" {\n")
	if d := os.Getenv("COHESITY_DOMAIN"); d != "" {
		fmt.Fprintf(&b, "  cluster_domain = %q\n", d)
	}
	if f := os.Getenv("COHESITY_CA_CERT_FILE"); f != "" {
		fmt.Fprintf(&b, "  ca_certificate = file(%q)\n", f)
	}
	if os.Getenv("COHESITY_INSECURE_SKIP_VERIFY") == "true" {
		b.WriteString("  insecure_skip_verify = true\n")
	}
	b.WriteString("}\n")
	return b.String()
}

// LegacyProviderConfig returns a provider block for LastSDKv2Version, which has no TLS settings.
func LegacyProviderConfig() string {
	var b strings.Builder
	b.WriteString("provider \"cohesity\" {\n")
	if d := os.Getenv("COHESITY_DOMAIN"); d != "" {
		fmt.Fprintf(&b, "  cluster_domain = %q\n", d)
	}
	b.WriteString("}\n")
	return b.String()
}

// NewClient builds an API client from the environment, for CheckDestroy and similar checks.
func NewClient() (*client.Client, error) {
	cfg := client.Config{
		ClusterVIP:         os.Getenv("COHESITY_IP"),
		ClusterUsername:    os.Getenv("COHESITY_USERNAME"),
		ClusterPassword:    os.Getenv("COHESITY_PASSWORD"),
		ClusterDomain:      os.Getenv("COHESITY_DOMAIN"),
		TLSServerName:      os.Getenv("COHESITY_TLS_SERVER_NAME"),
		InsecureSkipVerify: os.Getenv("COHESITY_INSECURE_SKIP_VERIFY") == "true",
	}
	if cfg.ClusterDomain == "" {
		cfg.ClusterDomain = "LOCAL"
	}
	if f := os.Getenv("COHESITY_CA_CERT_FILE"); f != "" {
		pem, err := os.ReadFile(f) // #nosec G304 G703 -- path set by the developer running the tests
		if err != nil {
			return nil, fmt.Errorf("reading COHESITY_CA_CERT_FILE: %w", err)
		}
		cfg.CACertificate = string(pem)
	}
	return client.New(cfg)
}

// MoveStateVersionChecks skips a test on Terraform versions without moved blocks
// between resource types, which were added in Terraform 1.8.
var MoveStateVersionChecks = []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_8_0)}

// StateCompatSteps creates resourceConfig with LastSDKv2Version, then plans the same
// configuration with the Framework provider and requires an empty plan.
func StateCompatSteps(resourceConfig string) []resource.TestStep {
	return []resource.TestStep{
		{
			ExternalProviders: map[string]resource.ExternalProvider{
				"cohesity": {Source: "cohesity/cohesity", VersionConstraint: LastSDKv2Version},
			},
			Config: LegacyProviderConfig() + resourceConfig,
		},
		{
			ProtoV6ProviderFactories: ProtoV6ProviderFactories,
			Config:                   ProviderConfig() + resourceConfig,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
			},
		},
	}
}

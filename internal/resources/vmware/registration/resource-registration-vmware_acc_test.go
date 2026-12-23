package registration_test

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"testing"

	"github.com/cohesity/go-sdk/v2/client/source"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/cohesity/terraform-provider-cohesity/internal/acctest"
	"github.com/cohesity/terraform-provider-cohesity/internal/client"
)

const resourceName = "cohesity_registration_vmware.test"

// config declares cohesity_registration_vmware with the given stream and latency limits.
func config(endpoint, username string, streams, newLatency, activeLatency int) string {
	return typedConfig("cohesity_registration_vmware", endpoint, username, streams, newLatency, activeLatency)
}

// typedConfig declares the source with the given resource type, so the SDKv2
// name cohesity_source_vmware can be used too.
func typedConfig(typeName, endpoint, username string, streams, newLatency, activeLatency int) string {
	return fmt.Sprintf(`
resource %q "test" {
  endpoint                  = %q
  username                  = %q
  vmware_type               = "VCenter"
  cap_streams_per_datastore = true
  number_of_streams         = %d
  enable_latency_throttling = true
  new_task_latency          = %d
  active_task_latency       = %d
}
`, typeName, endpoint, username, streams, newLatency, activeLatency)
}

// TestAccRegistrationVMware_basic registers a vCenter, changes its throttling limits in place,
// and imports it.
func TestAccRegistrationVMware_basic(t *testing.T) {
	env := acctest.RequireEnv(t, acctest.EnvVMwareEndpoint, acctest.EnvVMwareUsername, acctest.EnvVMwarePassword)
	endpoint, username := env[0], env[1]

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + config(endpoint, username, 5, 110, 120),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^\d+$`))),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("number_of_streams"), knownvalue.Int64Exact(5)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("new_task_latency"), knownvalue.Int64Exact(110)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("active_task_latency"), knownvalue.Int64Exact(120)),
				},
			},
			{
				Config: acctest.ProviderConfig() + config(endpoint, username, 20, 150, 100),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("number_of_streams"), knownvalue.Int64Exact(20)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("new_task_latency"), knownvalue.Int64Exact(150)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("active_task_latency"), knownvalue.Int64Exact(100)),
				},
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				// Secrets are not returned by the cluster, and SSL settings are not read back.
				ImportStateVerifyIgnore: []string{"password", "ca_certificate", "enable_ssl_verification"},
			},
		},
	})
}

// TestAccRegistrationVMware_moveFromSourceVMware registers the source as
// cohesity_source_vmware with the last SDKv2 release and moves it to
// cohesity_registration_vmware.
func TestAccRegistrationVMware_moveFromSourceVMware(t *testing.T) {
	env := acctest.RequireEnv(t, acctest.EnvVMwareEndpoint, acctest.EnvVMwareUsername, acctest.EnvVMwarePassword)
	acctest.SetLegacyVMwarePassword(t, env[2])

	resource.Test(t, resource.TestCase{
		PreCheck:               func() { acctest.PreCheck(t) },
		TerraformVersionChecks: acctest.MoveStateVersionChecks,
		CheckDestroy:           checkDestroy,
		Steps: []resource.TestStep{
			{
				ExternalProviders: map[string]resource.ExternalProvider{
					"cohesity": {Source: "cohesity/cohesity", VersionConstraint: acctest.LastSDKv2Version},
				},
				Config: acctest.LegacyProviderConfig() + typedConfig("cohesity_source_vmware", env[0], env[1], 5, 110, 120),
			},
			{
				ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
				Config: acctest.ProviderConfig() + config(env[0], env[1], 5, 110, 120) + `
moved {
  from = cohesity_source_vmware.test
  to   = cohesity_registration_vmware.test
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// checkDestroy verifies that every registration in state has been removed from the cluster.
func checkDestroy(s *terraform.State) error {
	c, err := acctest.NewClient()
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "cohesity_registration_vmware" {
			continue
		}
		id, err := strconv.ParseInt(rs.Primary.ID, 10, 64)
		if err != nil {
			return err
		}
		_, err = c.V2.Source.GetProtectionSourceRegistration(
			source.NewGetProtectionSourceRegistrationParamsWithContext(context.Background()).WithID(id), nil)
		if err == nil {
			return fmt.Errorf("VMware source registration %d still exists", id)
		}
		if !client.IsNotFound(err) {
			return err
		}
	}
	return nil
}

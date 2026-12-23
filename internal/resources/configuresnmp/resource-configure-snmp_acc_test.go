package configuresnmp_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"testing"

	"github.com/cohesity/go-sdk/v2/client/snmp_config"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/cohesity/terraform-provider-cohesity/internal/acctest"
)

const resourceName = "cohesity_configure_snmp.test"

// server returns an SNMP manager address the cluster can reach; the cluster rejects
// unreachable servers, even when disabling SNMP. Defaults to the cluster itself.
func server() string {
	if s := os.Getenv("COHESITY_SNMP_SERVER"); s != "" {
		return s
	}
	return os.Getenv("COHESITY_IP")
}

func v2cConfig() string {
	return fmt.Sprintf(`
resource "cohesity_configure_snmp" "test" {
  server = %q

  read_user {
    user_name = "tfaccro"
  }
  trap_user {
    user_name = "cohesityV2Public"
  }
}
`, server())
}

func v3Config() string {
	return fmt.Sprintf(`
resource "cohesity_configure_snmp" "test" {
  server       = %q
  agent_port   = 1161
  trap_port    = 1162
  snmp_version = "V3"

  read_user {
    user_name     = "tfaccro"
    auth_protocol = "SHA256"
    auth_password = "not-a-real-auth"
    priv_protocol = "AES"
    priv_password = "not-a-real-priv"
  }
  write_user {
    user_name     = "tfaccrw"
    auth_protocol = "SHA"
    auth_password = "not-a-real-auth"
  }
  trap_user {
    user_name = "tfacctrap"
  }
}
`, server())
}

func TestAccSNMP_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheckClusterSettings(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + v2cConfig(),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("snmp_version"), knownvalue.StringExact("V2C")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("agent_port"), knownvalue.Int64Exact(161)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("trap_port"), knownvalue.Int64Exact(162)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("read_user").AtSliceIndex(0).AtMapKey("user_name"), knownvalue.StringExact("tfaccro")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("write_user"), knownvalue.ListSizeExact(0)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^snmp-config-\d+$`))),
				},
			},
			{
				Config: acctest.ProviderConfig() + v3Config(),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("snmp_version"), knownvalue.StringExact("V3")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("agent_port"), knownvalue.Int64Exact(1161)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("read_user").AtSliceIndex(0).AtMapKey("auth_protocol"), knownvalue.StringExact("SHA256")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("read_user").AtSliceIndex(0).AtMapKey("priv_protocol"), knownvalue.StringExact("AES")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("write_user").AtSliceIndex(0).AtMapKey("user_name"), knownvalue.StringExact("tfaccrw")),
				},
				Check: checkCluster("kSnmpV3", "kAuthPriv", "kAuthNoPriv"),
			},
			{
				ResourceName:      resourceName,
				ImportState:       true,
				ImportStateVerify: true,
				ImportStateVerifyIgnore: []string{
					"read_user.0.auth_password", "read_user.0.priv_password", "write_user.0.auth_password",
				},
			},
			{
				// Going back to V2C with user_name left to the default.
				Config: acctest.ProviderConfig() + fmt.Sprintf(`
resource "cohesity_configure_snmp" "test" {
  server = %q

  read_user {}
}
`, server()),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("read_user").AtSliceIndex(0).AtMapKey("user_name"), knownvalue.StringExact("cohesityV2Public")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("trap_user"), knownvalue.ListSizeExact(0)),
				},
				Check: checkCluster("kSnmpV2", "kAuthPriv", ""),
			},
		},
	})
}

func TestAccSNMP_invalidProtocolRejectedAtPlan(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + `
resource "cohesity_configure_snmp" "test" {
  server = "192.0.2.1"
  read_user {
    auth_protocol = "BLAKE"
  }
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
		},
	})
}

func TestAccSNMP_disappears(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheckClusterSettings(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config:             acctest.ProviderConfig() + v2cConfig(),
				Check:              disableOutsideTerraform,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAccSNMP_stateCompat(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:     func() { acctest.PreCheckClusterSettings(t) },
		CheckDestroy: checkDestroy,
		Steps:        acctest.StateCompatSteps(v2cConfig()),
	})
}

func getConfig() (*snmp_config.GetSnmpConfigOK, error) {
	c, err := acctest.NewClient()
	if err != nil {
		return nil, err
	}
	return c.V2.SnmpConfig.GetSnmpConfig(snmp_config.NewGetSnmpConfigParamsWithContext(context.Background()), nil)
}

func disableOutsideTerraform(*terraform.State) error {
	got, err := getConfig()
	if err != nil {
		return err
	}
	c, err := acctest.NewClient()
	if err != nil {
		return err
	}
	body := got.Payload
	disable := "kOperationDisable"
	body.Operation = &disable
	_, err = c.V2.SnmpConfig.UpdateSnmpConfig(snmp_config.NewUpdateSnmpConfigParamsWithContext(context.Background()).WithBody(body), nil)
	return err
}

// checkCluster verifies what the cluster stored; an empty wantWrite means no write user.
func checkCluster(wantVersion, wantReadLevel, wantWriteLevel string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		got, err := getConfig()
		if err != nil {
			return err
		}
		c := got.Payload
		if c.Version == nil || *c.Version != wantVersion {
			return fmt.Errorf("cluster version = %v, want %s", c.Version, wantVersion)
		}
		if c.ReadUser == nil || c.ReadUser.SecurityLevel == nil || *c.ReadUser.SecurityLevel != wantReadLevel {
			return fmt.Errorf("cluster read user = %+v, want security level %s", c.ReadUser, wantReadLevel)
		}
		switch {
		case wantWriteLevel == "" && c.WriteUser != nil && c.WriteUser.UserName != nil:
			return fmt.Errorf("cluster still has write user %q", *c.WriteUser.UserName)
		case wantWriteLevel != "" && (c.WriteUser == nil || c.WriteUser.SecurityLevel == nil || *c.WriteUser.SecurityLevel != wantWriteLevel):
			return fmt.Errorf("cluster write user = %+v, want security level %s", c.WriteUser, wantWriteLevel)
		}
		return nil
	}
}

func checkDestroy(*terraform.State) error {
	got, err := getConfig()
	if err != nil {
		return err
	}
	if op := got.Payload.Operation; got.Payload.Server != nil && (op == nil || *op != "kOperationDisable") {
		return fmt.Errorf("SNMP is still enabled (operation %v)", op)
	}
	return nil
}

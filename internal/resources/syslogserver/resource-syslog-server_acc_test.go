package syslogserver_test

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"strconv"
	"testing"

	"github.com/cohesity/go-sdk/v2/client/syslog"
	sdkacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/cohesity/terraform-provider-cohesity/internal/acctest"
)

const resourceName = "cohesity_syslog_server.test"

func config(name, protocol string, port int, enabled bool, programs string) string {
	return acctest.ProviderConfig() + fmt.Sprintf(`
resource "cohesity_syslog_server" "test" {
  name           = %q
  ip_address     = "192.0.2.10"
  port           = %d
  protocol       = %q
  is_enabled     = %t
  program_names  = %s
}
`, name, port, protocol, enabled, programs)
}

func TestAccSyslogServer_basic(t *testing.T) {
	name := "tf-acc-" + sdkacctest.RandString(8)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: config(name, "udp", 514, false, `["sshd"]`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("protocol"), knownvalue.StringExact("udp")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("tls_enabled"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("is_enabled"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^\d+$`))),
				},
			},
			{
				Config: config(name+"-2", "udp", 1514, false, `["sshd", "cluster_audit"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("name"), knownvalue.StringExact(name+"-2")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("port"), knownvalue.Int64Exact(1514)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("program_names"),
						knownvalue.ListExact([]knownvalue.Check{knownvalue.StringExact("sshd"), knownvalue.StringExact("cluster_audit")})),
				},
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"ca_certificate"},
			},
		},
	})
}

func TestAccSyslogServer_udpWithTLSRejectedAtPlan(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + `
resource "cohesity_syslog_server" "test" {
  name           = "tf-acc-invalid"
  ip_address     = "192.0.2.10"
  port           = 514
  protocol       = "udp"
  tls_enabled    = true
  ca_certificate = "unused"
  program_names  = ["sshd"]
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`TLS is not supported with udp`),
			},
		},
	})
}

func TestAccSyslogServer_tlsWithoutCARejectedAtPlan(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + `
resource "cohesity_syslog_server" "test" {
  name          = "tf-acc-invalid"
  ip_address    = "192.0.2.10"
  port          = 6514
  protocol      = "tcp"
  program_names = ["sshd"]
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`ca_certificate is required when TLS is enabled`),
			},
		},
	})
}

func TestAccSyslogServer_tcpWithoutTLS(t *testing.T) {
	name := "tf-acc-" + sdkacctest.RandString(8)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + fmt.Sprintf(`
resource "cohesity_syslog_server" "test" {
  name          = %q
  ip_address    = "192.0.2.10"
  port          = 514
  protocol      = "tcp"
  tls_enabled   = false
  is_enabled    = false
  program_names = ["sshd"]
}
`, name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("tls_enabled"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("ca_certificate"), knownvalue.Null()),
				},
			},
		},
	})
}

func TestAccSyslogServer_disappears(t *testing.T) {
	name := "tf-acc-" + sdkacctest.RandString(8)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config:             config(name, "udp", 514, true, `["sshd"]`),
				Check:              deleteOutsideTerraform,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// v2.1.4 cannot complete an apply of this resource on Cohesity 7.5: it forces TLS on
// (rejected for udp), and its read requires HTTP 202 where 7.5 answers 200. No valid
// v2.1.4 state can be produced there, so run this only against clusters where v2.1.4 works.
func TestAccSyslogServer_stateCompat(t *testing.T) {
	if os.Getenv("COHESITY_ACC_LEGACY_SYSLOG") == "" {
		t.Skip("v2.1.4 cohesity_syslog_server does not work on Cohesity 7.5; set COHESITY_ACC_LEGACY_SYSLOG=1 to run against an older cluster")
	}
	name := "tf-acc-" + sdkacctest.RandString(8)
	resourceConfig := fmt.Sprintf(`
resource "cohesity_syslog_server" "test" {
  name           = %q
  ip_address     = "192.0.2.10"
  port           = 514
  protocol       = "udp"
  is_enabled     = false
  ca_certificate = "unused"
  program_names  = ["sshd"]
}
`, name)

	resource.Test(t, resource.TestCase{
		PreCheck:     func() { acctest.PreCheck(t) },
		CheckDestroy: checkDestroy,
		Steps:        acctest.StateCompatSteps(resourceConfig),
	})
}

func deleteOutsideTerraform(s *terraform.State) error {
	id, err := stateID(s)
	if err != nil {
		return err
	}
	c, err := acctest.NewClient()
	if err != nil {
		return err
	}
	_, err = c.V2.Syslog.RemoveSyslogServer(syslog.NewRemoveSyslogServerParamsWithContext(context.Background()).WithID(id), nil)
	return err
}

func checkDestroy(s *terraform.State) error {
	c, err := acctest.NewClient()
	if err != nil {
		return err
	}
	resp, err := c.V2.Syslog.GetSyslogServers(syslog.NewGetSyslogServersParamsWithContext(context.Background()), nil)
	if err != nil {
		return err
	}
	for _, rs := range s.RootModule().Resources {
		if rs.Type != "cohesity_syslog_server" {
			continue
		}
		for _, srv := range resp.Payload.SyslogServers {
			if srv.ID != nil && strconv.Itoa(int(*srv.ID)) == rs.Primary.ID {
				return fmt.Errorf("syslog server %s still exists", rs.Primary.ID)
			}
		}
	}
	return nil
}

func stateID(s *terraform.State) (int32, error) {
	rs, ok := s.RootModule().Resources[resourceName]
	if !ok {
		return 0, fmt.Errorf("%s not found in state", resourceName)
	}
	id, err := strconv.ParseInt(rs.Primary.ID, 10, 32)
	return int32(id), err
}

package configuresmtp_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/cohesity/go-sdk/v2/client/platform"
	"github.com/cohesity/go-sdk/v2/models"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/cohesity/terraform-provider-cohesity/internal/acctest"
)

const resourceName = "cohesity_configure_smtp.test"

const basicConfig = `
resource "cohesity_configure_smtp" "test" {
  smtp_server          = "smtp.example.com"
  port                 = 25
  sender_email_address = "tf-acc@example.com"
}
`

func TestAccSMTP_basic(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheckClusterSettings(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + basicConfig,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("smtp_server"), knownvalue.StringExact("smtp.example.com")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("port"), knownvalue.Int64Exact(25)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("use_ssl"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("username"), knownvalue.Null()),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("id"), knownvalue.StringRegexp(regexp.MustCompile(`^smtp-config-\d+$`))),
				},
			},
			{
				Config: acctest.ProviderConfig() + `
resource "cohesity_configure_smtp" "test" {
  smtp_server          = "smtp2.example.com"
  port                 = 465
  sender_email_address = "tf-acc-2@example.com"
  username             = "tf-acc"
  password             = "not-a-real-password"
  use_ssl              = true
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("smtp_server"), knownvalue.StringExact("smtp2.example.com")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("port"), knownvalue.Int64Exact(465)),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("username"), knownvalue.StringExact("tf-acc")),
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("use_ssl"), knownvalue.Bool(true)),
				},
			},
			{
				ResourceName:            resourceName,
				ImportState:             true,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: []string{"password"},
			},
			{
				// Removing the credentials must clear them on the cluster, not leave them behind.
				Config: acctest.ProviderConfig() + basicConfig,
				Check:  checkClusterUsername(""),
			},
		},
	})
}

func TestAccSMTP_isActive(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheckClusterSettings(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + basicConfig,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("is_active"), knownvalue.Bool(true)),
				},
			},
			{
				// Pausing email in the UI must survive an unrelated change made with Terraform.
				PreConfig: func() { pauseOutsideTerraform(t) },
				Config:    acctest.ProviderConfig() + strings.Replace(basicConfig, "= 25", "= 2525", 1),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("is_active"), knownvalue.Bool(false)),
				},
				Check: checkClusterActive(false),
			},
			{
				Config: acctest.ProviderConfig() + strings.Replace(basicConfig, "= 25", "= 2525\n  is_active = true", 1),
				Check:  checkClusterActive(true),
			},
		},
	})
}

func TestAccSMTP_disappears(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheckClusterSettings(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy,
		Steps: []resource.TestStep{
			{
				Config:             acctest.ProviderConfig() + basicConfig,
				Check:              clearOutsideTerraform,
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

func TestAccSMTP_stateCompat(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:     func() { acctest.PreCheckClusterSettings(t) },
		CheckDestroy: checkDestroy,
		Steps:        acctest.StateCompatSteps(basicConfig),
	})
}

func clearOutsideTerraform(*terraform.State) error {
	c, err := acctest.NewClient()
	if err != nil {
		return err
	}
	_, err = c.V2.Platform.ClearSMTPConfiguration(platform.NewClearSMTPConfigurationParamsWithContext(context.Background()), nil)
	return err
}

func pauseOutsideTerraform(t *testing.T) {
	t.Helper()
	c, err := acctest.NewClient()
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	got, err := c.V2.Platform.GetSMTPConfiguration(platform.NewGetSMTPConfigurationParamsWithContext(ctx), nil)
	if err != nil {
		t.Fatal(err)
	}
	inactive := false
	body := &models.UpdateSMTPParams{SMTPConfiguration: *got.Payload}
	body.IsActive = &inactive
	if _, err := c.V2.Platform.UpdateSMTPConfiguration(platform.NewUpdateSMTPConfigurationParamsWithContext(ctx).WithBody(body), nil); err != nil {
		t.Fatal(err)
	}
}

func checkClusterActive(want bool) resource.TestCheckFunc {
	return func(*terraform.State) error {
		c, err := acctest.NewClient()
		if err != nil {
			return err
		}
		resp, err := c.V2.Platform.GetSMTPConfiguration(platform.NewGetSMTPConfigurationParamsWithContext(context.Background()), nil)
		if err != nil {
			return err
		}
		if got := resp.Payload.IsActive; got == nil || *got != want {
			return fmt.Errorf("cluster SMTP isActive = %v, want %v", got, want)
		}
		return nil
	}
}

func checkClusterUsername(want string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		c, err := acctest.NewClient()
		if err != nil {
			return err
		}
		resp, err := c.V2.Platform.GetSMTPConfiguration(platform.NewGetSMTPConfigurationParamsWithContext(context.Background()), nil)
		if err != nil {
			return err
		}
		got := ""
		if resp.Payload.Username != nil {
			got = *resp.Payload.Username
		}
		if got != want {
			return fmt.Errorf("cluster SMTP username = %q, want %q", got, want)
		}
		return nil
	}
}

func checkDestroy(*terraform.State) error {
	c, err := acctest.NewClient()
	if err != nil {
		return err
	}
	resp, err := c.V2.Platform.GetSMTPConfiguration(platform.NewGetSMTPConfigurationParamsWithContext(context.Background()), nil)
	if err != nil {
		return err
	}
	if resp.Payload != nil && resp.Payload.Hostname != "" {
		return fmt.Errorf("SMTP is still configured with server %q", resp.Payload.Hostname)
	}
	return nil
}

package backuppolicy_test

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/cohesity/go-sdk/v2/client/policy"
	"github.com/cohesity/go-sdk/v2/models"
	sdkacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/cohesity/terraform-provider-cohesity/internal/acctest"
)

const (
	resourceName = "cohesity_backup_policy.test"

	// envTargetID names the ID of a registered archival target. Policies that use it are
	// only created and deleted; nothing is backed up to it.
	envTargetID = "COHESITY_ARCHIVAL_TARGET_ID"
)

const (
	incremental = `
      incremental {
        unit = "Days"
        day_schedule {
          frequency = 3
        }
      }`
	retention = `
      retention {
        unit     = "Weeks"
        duration = 1
      }`
	fullBackups = `
      full_backups {
        schedule {
          unit = "Weeks"
          week_schedule {
            day_of_week = ["Sunday"]
          }
        }
        retention {
          unit     = "Months"
          duration = 3
        }
      }`
)

func preCheck(t *testing.T) {
	t.Helper()
	acctest.PreCheck(t)
	if _, err := strconv.ParseInt(os.Getenv(envTargetID), 10, 64); err != nil {
		t.Fatalf("%s must be set to the ID of an archival target for acceptance tests", envTargetID)
	}
}

func randomName() string {
	return sdkacctest.RandomWithPrefix("tf-acc-backup-policy")
}

func primaryBackupTarget() string {
	return fmt.Sprintf(`
      primary_backup_target = {
        target_type = "Archival"
        archival_target_settings = {
          target_id = %s
        }
      }`, os.Getenv(envTargetID))
}

// policyConfig returns a policy with the given top-level attributes, contents of the regular
// block, and other blocks of backup_policy.
func policyConfig(name, attributes, regular, other string) string {
	return fmt.Sprintf(`
resource "cohesity_backup_policy" "test" {
  name = %q
  %s

  backup_policy {
    regular {%s
    }%s
  }
}
`, name, attributes, regular, other)
}

func applyStep(config string, action plancheck.ResourceActionType, checks ...statecheck.StateCheck) resource.TestStep {
	return resource.TestStep{
		Config: acctest.ProviderConfig() + config,
		ConfigPlanChecks: resource.ConfigPlanChecks{
			PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(resourceName, action)},
		},
		ConfigStateChecks: checks,
	}
}

func emptyPlanStep(config string) resource.TestStep {
	return applyStep(config, plancheck.ResourceActionNoop)
}

func importStep() resource.TestStep {
	return resource.TestStep{ResourceName: resourceName, ImportState: true, ImportStateVerify: true}
}

func regularPath(attribute string) tfjsonpath.Path {
	return tfjsonpath.New("backup_policy").AtSliceIndex(0).AtMapKey("regular").AtSliceIndex(0).AtMapKey(attribute)
}

func expectTarget() statecheck.StateCheck {
	id, _ := strconv.ParseInt(os.Getenv(envTargetID), 10, 64) // checked by preCheck
	return statecheck.ExpectKnownValue(resourceName, regularPath("primary_backup_target"), knownvalue.ObjectExact(map[string]knownvalue.Check{
		"target_type":              knownvalue.StringExact("Archival"),
		"archival_target_settings": knownvalue.ObjectExact(map[string]knownvalue.Check{"target_id": knownvalue.Int64Exact(id)}),
	}))
}

func TestAccBackupPolicy_basic(t *testing.T) {
	name := randomName()
	basic := policyConfig(name, ``, incremental+retention+primaryBackupTarget(), ``)
	withoutTarget := policyConfig(name, ``, incremental+retention, ``)
	updated := policyConfig(name+"-renamed", `description = "Managed by an acceptance test"
  retry_options {
    retries             = 5
    retry_interval_mins = 10
  }`, incremental+retention, ``)

	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy(name, name+"-renamed"),
		Steps: []resource.TestStep{
			applyStep(basic, plancheck.ResourceActionCreate,
				statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("id"), knownvalue.NotNull()),
				statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("version"), knownvalue.Int64Exact(0)),
				statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("last_modification_time_usecs"), knownvalue.NotNull()),
				expectTarget(),
			),
			importStep(),
			// The target is kept when it is removed from the configuration.
			emptyPlanStep(withoutTarget),
			applyStep(updated, plancheck.ResourceActionUpdate,
				statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("name"), knownvalue.StringExact(name+"-renamed")),
				statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("description"), knownvalue.StringExact("Managed by an acceptance test")),
				statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("retry_options").AtSliceIndex(0).AtMapKey("retries"), knownvalue.Int64Exact(5)),
				expectTarget(),
			),
			importStep(),
			applyStep(withoutTarget, plancheck.ResourceActionUpdate,
				statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("description"), knownvalue.Null()),
				statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("retry_options"), knownvalue.ListSizeExact(0)),
				expectTarget(),
			),
		},
	})
}

func TestAccBackupPolicy_schedules(t *testing.T) {
	for test, tt := range map[string]struct{ regular, other string }{
		"hourly": {`
      incremental {
        unit = "Hours"
        hour_schedule {
          frequency = 6
        }
      }`, ``},
		"full": {incremental + `
      full {
        unit = "Months"
        month_schedule {
          day_of_week   = ["Saturday"]
          week_of_month = "Last"
        }
      }`, ``},
		"log": {incremental, `
    log {
      schedule {
        unit = "Hours"
        hour_schedule {
          frequency = 4
        }
      }
      retention {
        unit     = "Days"
        duration = 3
      }
    }`},
		"bmr": {incremental, `
    bmr {
      schedule {
        unit = "Months"
        month_schedule {
          day_of_month = 18
        }
      }
      retention {
        unit     = "Months"
        duration = 1
      }
    }`},
		"cdp": {incremental, `
    cdp {
      retention {
        unit     = "Hours"
        duration = 4
      }
    }`},
	} {
		t.Run(test, func(t *testing.T) {
			name := randomName()
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { preCheck(t) },
				ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
				CheckDestroy:             checkDestroy(name),
				Steps: []resource.TestStep{
					applyStep(policyConfig(name, ``, tt.regular+retention+primaryBackupTarget(), tt.other), plancheck.ResourceActionCreate),
					importStep(),
					// Removing the block removes the schedule from the cluster.
					applyStep(policyConfig(name, ``, incremental+retention+primaryBackupTarget(), ``), plancheck.ResourceActionUpdate,
						statecheck.ExpectKnownValue(resourceName, regularPath("full"), knownvalue.ListSizeExact(0)),
						statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("backup_policy").AtSliceIndex(0).AtMapKey("log"), knownvalue.ListSizeExact(0)),
						statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("backup_policy").AtSliceIndex(0).AtMapKey("bmr"), knownvalue.ListSizeExact(0)),
						statecheck.ExpectKnownValue(resourceName, tfjsonpath.New("backup_policy").AtSliceIndex(0).AtMapKey("cdp"), knownvalue.ListSizeExact(0)),
					),
					importStep(),
				},
			})
		})
	}
}

func TestAccBackupPolicy_calendarBasedScheduling(t *testing.T) {
	const cbs = `is_cbs_enabled = true`
	name := randomName()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy(name),
		Steps: []resource.TestStep{
			{
				Config: acctest.ProviderConfig() + policyConfig(name, cbs, incremental+fullBackups+retention+primaryBackupTarget(), ``),
				Check:  checkFullBackups(name, 1),
			},
			importStep(),
			{
				// full_backups has its own retention, so on its own it needs no other.
				Config: acctest.ProviderConfig() + policyConfig(name, cbs, fullBackups+primaryBackupTarget(), ``),
				Check:  checkFullBackups(name, 1),
			},
			importStep(),
			{
				Config: acctest.ProviderConfig() + policyConfig(name, `is_cbs_enabled = false`, incremental+retention+primaryBackupTarget(), ``),
				Check:  checkFullBackups(name, 0),
			},
		},
	})
}

func TestAccBackupPolicy_disappears(t *testing.T) {
	name := randomName()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { preCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy:             checkDestroy(name),
		Steps: []resource.TestStep{
			{
				Config:             acctest.ProviderConfig() + policyConfig(name, ``, incremental+retention+primaryBackupTarget(), ``),
				Check:              deleteOutsideTerraform(name),
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// v2.1.4 cannot set a primary backup target, so this needs a cluster that accepts policies
// without one. It runs only while COHESITY_ARCHIVAL_TARGET_ID is not set.
func TestAccBackupPolicy_stateCompat(t *testing.T) {
	if os.Getenv(envTargetID) != "" {
		t.Skipf("%s is set: v2.1.4 cannot create policies on clusters that require a primary backup target", envTargetID)
	}
	name := randomName()
	resource.Test(t, resource.TestCase{
		PreCheck:     func() { acctest.PreCheck(t) },
		CheckDestroy: checkDestroy(name),
		Steps:        acctest.StateCompatSteps(policyConfig(name, ``, incremental+retention, ``)),
	})
}

// findPolicy returns the policy with the given name, or nil. It lists all policies because
// the cluster keeps returning deleted ones when asked for them by ID.
func findPolicy(name string) (*models.ProtectionPolicyResponse, error) {
	c, err := acctest.NewClient()
	if err != nil {
		return nil, err
	}
	list, err := c.V2.Policy.GetProtectionPolicies(policy.NewGetProtectionPoliciesParamsWithContext(context.Background()), nil)
	if err != nil {
		return nil, err
	}
	if list.Payload == nil {
		return nil, errors.New("the cluster returned an empty policy list")
	}
	for _, p := range list.Payload.Policies {
		if p != nil && p.Name != nil && *p.Name == name {
			return p, nil
		}
	}
	return nil, nil
}

// checkFullBackups verifies what the cluster stored: it accepts full_backups that it drops.
func checkFullBackups(name string, want int) resource.TestCheckFunc {
	return func(*terraform.State) error {
		p, err := findPolicy(name)
		if err != nil {
			return err
		}
		if p == nil || p.BackupPolicy == nil || p.BackupPolicy.Regular == nil {
			return fmt.Errorf("policy %s is missing or incomplete on the cluster", name)
		}
		if got := len(p.BackupPolicy.Regular.FullBackups); got != want {
			return fmt.Errorf("the cluster has %d full_backups, want %d", got, want)
		}
		return nil
	}
}

func deleteOutsideTerraform(name string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		p, err := findPolicy(name)
		if err != nil {
			return err
		}
		if p == nil || p.ID == nil {
			return fmt.Errorf("policy %s not found", name)
		}
		c, err := acctest.NewClient()
		if err != nil {
			return err
		}
		_, err = c.V2.Policy.DeleteProtectionPolicy(policy.NewDeleteProtectionPolicyParamsWithContext(context.Background()).WithID(*p.ID), nil)
		return err
	}
}

func checkDestroy(names ...string) resource.TestCheckFunc {
	return func(*terraform.State) error {
		for _, name := range names {
			p, err := findPolicy(name)
			if err != nil {
				return err
			}
			if p != nil {
				return fmt.Errorf("policy %s still exists", name)
			}
		}
		return nil
	}
}

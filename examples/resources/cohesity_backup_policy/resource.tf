resource "cohesity_backup_policy" "example" {
  name        = "daily"
  description = "Incremental every day, full every Sunday"

  backup_policy {
    regular {
      incremental {
        unit = "Days"
        day_schedule {
          frequency = 1
        }
      }
      full {
        unit = "Weeks"
        week_schedule {
          day_of_week = ["Sunday"]
        }
      }
      retention {
        unit     = "Weeks"
        duration = 2
      }
    }
  }
}

# Back up directly to a registered archival target. Some clusters accept only such policies.
resource "cohesity_backup_policy" "archival" {
  name = "daily-archival"

  backup_policy {
    regular {
      incremental {
        unit = "Days"
        day_schedule {
          frequency = 1
        }
      }
      retention {
        unit     = "Weeks"
        duration = 2
      }
      primary_backup_target = {
        target_type = "Archival"
        archival_target_settings = {
          target_id = 1234
        }
      }
    }
  }
}

# Full backups with their own schedule and retention.
resource "cohesity_backup_policy" "full_backups" {
  name           = "daily-and-monthly"
  is_cbs_enabled = true

  backup_policy {
    regular {
      incremental {
        unit = "Days"
        day_schedule {
          frequency = 1
        }
      }
      retention {
        unit     = "Weeks"
        duration = 2
      }
      full_backups {
        schedule {
          unit = "Months"
          month_schedule {
            day_of_week   = ["Sunday"]
            week_of_month = "First"
          }
        }
        retention {
          unit     = "Months"
          duration = 6
        }
      }
    }
  }
}

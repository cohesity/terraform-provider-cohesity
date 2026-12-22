package backuppolicy

// ResourceCohesityBackupPolicy is the name of the resource, without the provider prefix.
const ResourceCohesityBackupPolicy = "backup_policy"

// Field names.
const (
	BackupPolicyFieldID                                  = "id"
	BackupPolicyFieldName                                = "name"
	BackupPolicyFieldDescription                         = "description"
	BackupPolicyFieldDataLock                            = "data_lock"
	BackupPolicyFieldVersion                             = "version"
	BackupPolicyFieldIsCBSEnabled                        = "is_cbs_enabled"
	BackupPolicyFieldLastModificationTimeUsecs           = "last_modification_time_usecs"
	BackupPolicyFieldSkipIntervalMins                    = "skip_interval_mins"
	BackupPolicyFieldEnableSmartLocalRetentionAdjustment = "enable_smart_local_retention_adjustment"
	BackupPolicyFieldRetryOptions                        = "retry_options"
	BackupPolicyFieldRetries                             = "retries"
	BackupPolicyFieldRetryIntervalMins                   = "retry_interval_mins"
	BackupPolicyFieldBackupPolicy                        = "backup_policy"
	BackupPolicyFieldRegular                             = "regular"
	BackupPolicyFieldIncremental                         = "incremental"
	BackupPolicyFieldFull                                = "full"
	BackupPolicyFieldFullBackups                         = "full_backups"
	BackupPolicyFieldSchedule                            = "schedule"
	BackupPolicyFieldRetention                           = "retention"
	BackupPolicyFieldPrimaryBackupTarget                 = "primary_backup_target"
	BackupPolicyFieldTargetType                          = "target_type"
	BackupPolicyFieldArchivalTargetSettings              = "archival_target_settings"
	BackupPolicyFieldTargetID                            = "target_id"
	BackupPolicyFieldLog                                 = "log"
	BackupPolicyFieldBMR                                 = "bmr"
	BackupPolicyFieldCDP                                 = "cdp"
	BackupPolicyFieldStorageArraySnapshot                = "storage_array_snapshot"
	BackupPolicyFieldRunTimeouts                         = "run_timeouts"
	BackupPolicyFieldTimeoutMinutes                      = "timeout_minutes"
	BackupPolicyFieldBackupType                          = "backup_type"
	BackupPolicyFieldUnit                                = "unit"
	BackupPolicyFieldDuration                            = "duration"
	BackupPolicyFieldDataLockConfig                      = "data_lock_config"
	BackupPolicyFieldMode                                = "mode"
	BackupPolicyFieldEnableWormOnExternalTarget          = "enable_worm_on_external_target"
	BackupPolicyFieldMinuteSchedule                      = "minute_schedule"
	BackupPolicyFieldHourSchedule                        = "hour_schedule"
	BackupPolicyFieldDaySchedule                         = "day_schedule"
	BackupPolicyFieldWeekSchedule                        = "week_schedule"
	BackupPolicyFieldMonthSchedule                       = "month_schedule"
	BackupPolicyFieldYearSchedule                        = "year_schedule"
	BackupPolicyFieldFrequency                           = "frequency"
	BackupPolicyFieldDayOfWeek                           = "day_of_week"
	BackupPolicyFieldWeekOfMonth                         = "week_of_month"
	BackupPolicyFieldDayOfMonth                          = "day_of_month"
	BackupPolicyFieldDayOfYear                           = "day_of_year"
)

// Defaults.
const (
	defaultRetries           = 3
	defaultRetryIntervalMins = 5
)

// Primary backup target types.
const (
	targetTypeLocal    = "Local"
	targetTypeArchival = "Archival"
)

// deletedPolicySuffix is what the cluster appends to the name of a deleted policy.
const deletedPolicySuffix = "_DELETED"

// Accepted values.
var (
	// BackupPolicyTargetTypes are the values of primary_backup_target target_type.
	BackupPolicyTargetTypes = []string{targetTypeLocal, targetTypeArchival}
	// BackupPolicyLockModes are the values of data_lock and data_lock_config mode.
	BackupPolicyLockModes = []string{"Compliance", "Administrative"}
	// BackupPolicyRetentionUnits are the values of retention and data_lock_config unit.
	BackupPolicyRetentionUnits = []string{"Days", "Weeks", "Months", "Years"}
	// BackupPolicyCDPRetentionUnits are the values of cdp retention unit.
	BackupPolicyCDPRetentionUnits = []string{"Minutes", "Hours"}
	// BackupPolicyLogScheduleUnits are the values of log schedule unit.
	BackupPolicyLogScheduleUnits = []string{"Minutes", "Hours"}
	// BackupPolicyIncrementalScheduleUnits are the values of incremental and storage_array_snapshot schedule unit.
	BackupPolicyIncrementalScheduleUnits = []string{"Minutes", "Hours", "Days", "Weeks", "Months", "Years"}
	// BackupPolicyFullScheduleUnits are the values of full, full_backups and bmr schedule unit.
	BackupPolicyFullScheduleUnits = []string{"Days", "Weeks", "Months", "Years", "ProtectOnce"}
	// BackupPolicyDaysOfWeek are the values of day_of_week.
	BackupPolicyDaysOfWeek = []string{"Sunday", "Monday", "Tuesday", "Wednesday", "Thursday", "Friday", "Saturday"}
	// BackupPolicyWeeksOfMonth are the values of week_of_month.
	BackupPolicyWeeksOfMonth = []string{"First", "Second", "Third", "Fourth", "Last"}
	// BackupPolicyDaysOfYear are the values of day_of_year.
	BackupPolicyDaysOfYear = []string{"First", "Last"}
	// BackupPolicyRunTimeoutBackupTypes are the values of run_timeouts backup_type.
	BackupPolicyRunTimeoutBackupTypes = []string{"kRegular", "kFull", "kLog", "kSystem", "kHydrateCDP", "kStorageArraySnapshot"}
)

// Descriptions of the resource and its top-level attributes and blocks.
const (
	BackupPolicyDescResource                            = "Manages a Cohesity protection policy: backup schedules, retention and retry settings."
	BackupPolicyDescID                                  = "Policy ID assigned by the cluster."
	BackupPolicyDescName                                = "Name of the policy."
	BackupPolicyDescDescription                         = "Description of the policy."
	BackupPolicyDescDataLock                            = "WORM lock type for the whole policy: Compliance or Administrative. Deprecated by the Cohesity API; use data_lock_config in a retention block instead. The cluster does not return it, so changes made outside Terraform are not detected."
	BackupPolicyDescVersion                             = "Format the cluster stores the policy in: 1 with calendar-based scheduling (is_cbs_enabled), otherwise 0. The cluster chooses it, so a configured value has no effect."
	BackupPolicyDescIsCBSEnabled                        = "Whether the policy uses calendar-based scheduling. Required for full_backups, and cannot be combined with full. Set it to false to convert a policy back; removing it changes nothing on the cluster. The cluster does not return it, so changes made outside Terraform are not detected."
	BackupPolicyDescLastModificationTimeUsecs           = "Time the policy was last modified, in microseconds since the epoch. Set by the cluster on every change; leave it unset."
	BackupPolicyDescSkipIntervalMins                    = "Minutes a queued run may wait before a new run of the same protection group is skipped. The cluster does not return it, so changes made outside Terraform are not detected."
	BackupPolicyDescEnableSmartLocalRetentionAdjustment = "Whether local retention is extended when a replication or archival copy fails."
	BackupPolicyDescRetryOptions                        = "Retry settings for failed runs."
	BackupPolicyDescRetries                             = "Number of times to retry capturing snapshots before the protection group run fails. Defaults to 3."
	BackupPolicyDescRetryIntervalMins                   = "Minutes to wait before retrying a failed protection group. Defaults to 5."
	BackupPolicyDescBackupPolicy                        = "Backup schedules and retention."
)

// Descriptions of the blocks in backup_policy.
const (
	BackupPolicyDescRegular                       = "Incremental and full backup settings."
	BackupPolicyDescRegularRetention              = "Retention of the incremental and full backups. Required with incremental or full, and must be left out when only full_backups is set."
	BackupPolicyDescIncremental                   = "Incremental backup schedule."
	BackupPolicyDescFull                          = "Full backup schedule. Uses the retention of the regular block. Cannot be combined with is_cbs_enabled; use full_backups instead."
	BackupPolicyDescFullBackups                   = "Full backup schedule with its own retention. Requires is_cbs_enabled = true. Set either full or full_backups."
	BackupPolicyDescFullBackupsSchedule           = "Full backup schedule."
	BackupPolicyDescFullBackupsRetention          = "Retention of the full backups."
	BackupPolicyDescPrimaryBackupTarget           = "Where backups are stored. If omitted, new policies use the cluster's default and existing policies keep their target. DataProtect for cloud (NextGen) clusters require an Archival target."
	BackupPolicyDescTargetType                    = "Local for the Cohesity cluster, or Archival for an external target. NextGen clusters reject Local."
	BackupPolicyDescArchivalTargetSettings        = "External target. Required when target_type is Archival."
	BackupPolicyDescTargetID                      = "ID of the external target."
	BackupPolicyDescLog                           = "Log backup settings."
	BackupPolicyDescLogSchedule                   = "Log backup schedule."
	BackupPolicyDescLogRetention                  = "Retention of the log backups."
	BackupPolicyDescBMR                           = "Bare machine recovery (BMR) backup settings."
	BackupPolicyDescBMRSchedule                   = "BMR backup schedule."
	BackupPolicyDescBMRRetention                  = "Retention of the BMR backups."
	BackupPolicyDescCDP                           = "Continuous data protection (CDP) settings."
	BackupPolicyDescCDPRetention                  = "Retention of the CDP backups."
	BackupPolicyDescStorageArraySnapshot          = "Storage array snapshot settings."
	BackupPolicyDescStorageArraySnapshotSchedule  = "Storage array snapshot schedule."
	BackupPolicyDescStorageArraySnapshotRetention = "Retention of the storage array snapshots."
	BackupPolicyDescRunTimeouts                   = "Run timeouts, one block per backup type."
	BackupPolicyDescTimeoutMinutes                = "Timeout in minutes."
	BackupPolicyDescBackupType                    = "Backup type the timeout applies to."
)

// Descriptions shared by every retention block.
const (
	BackupPolicyDescRetentionUnit              = "Retention unit. A month counts as 30 days and a year as 365 days."
	BackupPolicyDescRetentionDuration          = "Number of units to retain the backup for."
	BackupPolicyDescDataLockConfig             = "WORM retention settings."
	BackupPolicyDescLockMode                   = "WORM lock type."
	BackupPolicyDescLockUnit                   = "Lock duration unit."
	BackupPolicyDescLockDuration               = "Number of units to lock the backup for."
	BackupPolicyDescEnableWormOnExternalTarget = "Whether the lock also applies to copies on external targets."
)

// Descriptions shared by the schedule blocks.
const (
	BackupPolicyDescScheduleUnit           = "Schedule unit."
	BackupPolicyDescFullScheduleUnit       = "Schedule unit. ProtectOnce runs a single time."
	BackupPolicyDescMinuteSchedule         = "Run every N minutes."
	BackupPolicyDescHourSchedule           = "Run every N hours."
	BackupPolicyDescDaySchedule            = "Run every N days."
	BackupPolicyDescWeekSchedule           = "Run on given days of the week."
	BackupPolicyDescMonthSchedule          = "Run on a given day of the month."
	BackupPolicyDescYearSchedule           = "Run on a given day of the year."
	BackupPolicyDescFrequency              = "Number of units between runs."
	BackupPolicyDescWeekScheduleDayOfWeek  = "Days of the week to run on, for example Monday."
	BackupPolicyDescMonthScheduleDayOfWeek = "Days of the week to run on. Combine with week_of_month."
	BackupPolicyDescWeekOfMonth            = "Week of the month to run in."
	BackupPolicyDescDayOfMonth             = "Day of the month to run on, for example 18."
	BackupPolicyDescDayOfYear              = "Day of the year to run on."
)

// Error summaries.
const (
	BackupPolicyErrOutOfRange    = "Value out of range"
	BackupPolicyErrInvalidConfig = "Invalid backup policy configuration"
	BackupPolicyErrCreate        = "Error creating backup policy"
	BackupPolicyErrRead          = "Error reading backup policy"
	BackupPolicyErrUpdate        = "Error updating backup policy"
	BackupPolicyErrDelete        = "Error deleting backup policy"
)

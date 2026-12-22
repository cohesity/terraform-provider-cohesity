package backuppolicy

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// BackupPolicyModel is the Terraform model of cohesity_backup_policy.
//
// Blocks are decoded into slices because the state shape inherited from the SDKv2
// provider is a list even where only one block is allowed. A slice cannot hold an
// unknown block, so decode this model only when everything is known (create, read,
// update), never while planning.
type BackupPolicyModel struct {
	ID                                  types.String               `tfsdk:"id"`
	Name                                types.String               `tfsdk:"name"`
	Description                         types.String               `tfsdk:"description"`
	DataLock                            types.String               `tfsdk:"data_lock"`
	Version                             types.Int64                `tfsdk:"version"`
	IsCBSEnabled                        types.Bool                 `tfsdk:"is_cbs_enabled"`
	LastModificationTimeUsecs           types.Int64                `tfsdk:"last_modification_time_usecs"`
	SkipIntervalMins                    types.Int64                `tfsdk:"skip_interval_mins"`
	EnableSmartLocalRetentionAdjustment types.Bool                 `tfsdk:"enable_smart_local_retention_adjustment"`
	RetryOptions                        []BackupPolicyRetryOptions `tfsdk:"retry_options"`
	BackupPolicy                        []BackupPolicySettings     `tfsdk:"backup_policy"`
}

type BackupPolicyRetryOptions struct {
	Retries           types.Int64 `tfsdk:"retries"`
	RetryIntervalMins types.Int64 `tfsdk:"retry_interval_mins"`
}

// BackupPolicySettings is the backup_policy block.
type BackupPolicySettings struct {
	Regular              []BackupPolicyRegular              `tfsdk:"regular"`
	Log                  []BackupPolicyLog                  `tfsdk:"log"`
	BMR                  []BackupPolicyBMR                  `tfsdk:"bmr"`
	CDP                  []BackupPolicyCDP                  `tfsdk:"cdp"`
	StorageArraySnapshot []BackupPolicyStorageArraySnapshot `tfsdk:"storage_array_snapshot"`
	RunTimeouts          []BackupPolicyRunTimeout           `tfsdk:"run_timeouts"`
}

type BackupPolicyRegular struct {
	Incremental []BackupPolicyIncrementalSchedule `tfsdk:"incremental"`
	Full        []BackupPolicyFullSchedule        `tfsdk:"full"`
	FullBackups []BackupPolicyFullBackup          `tfsdk:"full_backups"`
	Retention   []BackupPolicyRetention           `tfsdk:"retention"`
	// PrimaryBackupTarget holds a BackupPolicyPrimaryBackupTarget. It is computed, so unlike
	// the blocks it can be unknown when the policy is created or updated.
	PrimaryBackupTarget types.Object `tfsdk:"primary_backup_target"`
}

type BackupPolicyPrimaryBackupTarget struct {
	TargetType             types.String                        `tfsdk:"target_type"`
	ArchivalTargetSettings *BackupPolicyArchivalTargetSettings `tfsdk:"archival_target_settings"`
}

type BackupPolicyArchivalTargetSettings struct {
	TargetID types.Int64 `tfsdk:"target_id"`
}

var (
	archivalTargetSettingsTypes = map[string]attr.Type{BackupPolicyFieldTargetID: types.Int64Type}
	primaryBackupTargetTypes    = map[string]attr.Type{
		BackupPolicyFieldTargetType:             types.StringType,
		BackupPolicyFieldArchivalTargetSettings: types.ObjectType{AttrTypes: archivalTargetSettingsTypes},
	}
)

type BackupPolicyFullBackup struct {
	Schedule  []BackupPolicyFullSchedule `tfsdk:"schedule"`
	Retention []BackupPolicyRetention    `tfsdk:"retention"`
}

type BackupPolicyLog struct {
	Schedule  []BackupPolicyLogSchedule `tfsdk:"schedule"`
	Retention []BackupPolicyRetention   `tfsdk:"retention"`
}

type BackupPolicyBMR struct {
	Schedule  []BackupPolicyFullSchedule `tfsdk:"schedule"`
	Retention []BackupPolicyRetention    `tfsdk:"retention"`
}

type BackupPolicyCDP struct {
	Retention []BackupPolicyRetention `tfsdk:"retention"`
}

type BackupPolicyStorageArraySnapshot struct {
	Schedule  []BackupPolicyIncrementalSchedule `tfsdk:"schedule"`
	Retention []BackupPolicyRetention           `tfsdk:"retention"`
}

type BackupPolicyRunTimeout struct {
	TimeoutMinutes types.Int64  `tfsdk:"timeout_minutes"`
	BackupType     types.String `tfsdk:"backup_type"`
}

type BackupPolicyRetention struct {
	Unit           types.String                 `tfsdk:"unit"`
	Duration       types.Int64                  `tfsdk:"duration"`
	DataLockConfig []BackupPolicyDataLockConfig `tfsdk:"data_lock_config"`
}

type BackupPolicyDataLockConfig struct {
	Mode                       types.String `tfsdk:"mode"`
	Unit                       types.String `tfsdk:"unit"`
	Duration                   types.Int64  `tfsdk:"duration"`
	EnableWormOnExternalTarget types.Bool   `tfsdk:"enable_worm_on_external_target"`
}

type BackupPolicyLogSchedule struct {
	Unit           types.String            `tfsdk:"unit"`
	MinuteSchedule []BackupPolicyFrequency `tfsdk:"minute_schedule"`
	HourSchedule   []BackupPolicyFrequency `tfsdk:"hour_schedule"`
}

// BackupPolicyIncrementalSchedule is also the storage array snapshot schedule.
type BackupPolicyIncrementalSchedule struct {
	Unit           types.String                `tfsdk:"unit"`
	MinuteSchedule []BackupPolicyFrequency     `tfsdk:"minute_schedule"`
	HourSchedule   []BackupPolicyFrequency     `tfsdk:"hour_schedule"`
	DaySchedule    []BackupPolicyFrequency     `tfsdk:"day_schedule"`
	WeekSchedule   []BackupPolicyWeekSchedule  `tfsdk:"week_schedule"`
	MonthSchedule  []BackupPolicyMonthSchedule `tfsdk:"month_schedule"`
	YearSchedule   []BackupPolicyYearSchedule  `tfsdk:"year_schedule"`
}

// BackupPolicyFullSchedule is also the BMR schedule.
type BackupPolicyFullSchedule struct {
	Unit          types.String                `tfsdk:"unit"`
	DaySchedule   []BackupPolicyFrequency     `tfsdk:"day_schedule"`
	WeekSchedule  []BackupPolicyWeekSchedule  `tfsdk:"week_schedule"`
	MonthSchedule []BackupPolicyMonthSchedule `tfsdk:"month_schedule"`
	YearSchedule  []BackupPolicyYearSchedule  `tfsdk:"year_schedule"`
}

type BackupPolicyFrequency struct {
	Frequency types.Int64 `tfsdk:"frequency"`
}

type BackupPolicyWeekSchedule struct {
	DayOfWeek types.List `tfsdk:"day_of_week"`
}

type BackupPolicyMonthSchedule struct {
	DayOfWeek   types.List   `tfsdk:"day_of_week"`
	WeekOfMonth types.String `tfsdk:"week_of_month"`
	DayOfMonth  types.Int64  `tfsdk:"day_of_month"`
}

type BackupPolicyYearSchedule struct {
	DayOfYear types.String `tfsdk:"day_of_year"`
}

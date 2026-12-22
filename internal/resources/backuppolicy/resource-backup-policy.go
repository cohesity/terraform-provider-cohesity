// Package backuppolicy implements cohesity_backup_policy, a Cohesity protection policy.
package backuppolicy

import (
	"context"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strings"

	"github.com/cohesity/go-sdk/v2/client/policy"
	"github.com/cohesity/go-sdk/v2/models"
	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"

	"github.com/cohesity/terraform-provider-cohesity/internal/client"
)

var (
	_ resource.Resource                   = (*backupPolicyResource)(nil)
	_ resource.ResourceWithConfigure      = (*backupPolicyResource)(nil)
	_ resource.ResourceWithImportState    = (*backupPolicyResource)(nil)
	_ resource.ResourceWithModifyPlan     = (*backupPolicyResource)(nil)
	_ resource.ResourceWithValidateConfig = (*backupPolicyResource)(nil)
)

type (
	attributes = map[string]schema.Attribute
	blocks     = map[string]schema.Block
)

// NewResource returns the cohesity_backup_policy resource.
func NewResource() resource.Resource {
	return &backupPolicyResource{}
}

type backupPolicyResource struct {
	client *client.Client
}

func (r *backupPolicyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + ResourceCohesityBackupPolicy
}

func (r *backupPolicyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = policySchema()
}

func (r *backupPolicyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	if req.ProviderData == nil {
		return
	}
	c, ok := req.ProviderData.(*client.Client)
	if !ok {
		resp.Diagnostics.AddError("Unexpected provider data", fmt.Sprintf("Expected *client.Client, got %T.", req.ProviderData))
		return
	}
	r.client = c
}

func (r *backupPolicyResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	planClusterValues(ctx, req, resp)
}

func (r *backupPolicyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan BackupPolicyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := plan.toAPI(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.V2.Policy.CreateProtectionPolicy(
		policy.NewCreateProtectionPolicyParamsWithContext(ctx).WithBody(body), nil)
	if err != nil {
		resp.Diagnostics.AddError(BackupPolicyErrCreate, err.Error())
		return
	}
	if created.Payload == nil || created.Payload.ID == nil {
		resp.Diagnostics.AddError(BackupPolicyErrCreate, "The cluster did not return an ID for the new policy.")
		return
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, created.Payload)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *backupPolicyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state BackupPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	current, err := r.get(ctx, state.ID.ValueString())
	if err != nil {
		resp.Diagnostics.AddError(BackupPolicyErrRead, err.Error())
		return
	}
	if current == nil {
		resp.State.RemoveResource(ctx)
		return
	}
	resp.Diagnostics.Append(state.fromAPI(ctx, current)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

func (r *backupPolicyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state BackupPolicyModel
	var cbs types.Bool
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(BackupPolicyFieldIsCBSEnabled), &cbs)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	current, err := r.get(ctx, id)
	if err != nil {
		resp.Diagnostics.AddError(BackupPolicyErrUpdate, err.Error())
		return
	}
	if current == nil {
		resp.Diagnostics.AddError(BackupPolicyErrUpdate, fmt.Sprintf("Policy %s no longer exists on the cluster. Plan again to recreate it.", id))
		return
	}

	// The modification time read above goes back with the update, so the cluster rejects it
	// if the policy was changed in between.
	body := &models.ProtectionPolicyRequest{ProtectionPolicy: current.ProtectionPolicy}
	resp.Diagnostics.Append(plan.applyTo(ctx, &body.ProtectionPolicy)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The plan cannot tell a configured false from the one v2.1.4 stored when it was not
	// configured. Only the first converts the policy to a single schedule.
	if !cbs.IsNull() {
		body.IsCBSEnabled = boolPointer(cbs)
	}
	updated, err := r.client.V2.Policy.UpdateProtectionPolicy(
		policy.NewUpdateProtectionPolicyParamsWithContext(ctx).WithID(id).WithBody(body), nil)
	if err != nil {
		resp.Diagnostics.AddError(BackupPolicyErrUpdate, err.Error())
		return
	}
	if updated.Payload == nil {
		resp.Diagnostics.AddError(BackupPolicyErrUpdate, "The cluster did not return the updated policy.")
		return
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, updated.Payload)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *backupPolicyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state BackupPolicyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	_, err := r.client.V2.Policy.DeleteProtectionPolicy(policy.NewDeleteProtectionPolicyParamsWithContext(ctx).WithID(id), nil)
	if err == nil {
		return
	}
	if current, getErr := r.get(ctx, id); getErr == nil && current == nil {
		return
	}
	resp.Diagnostics.AddError(BackupPolicyErrDelete, err.Error())
}

func (r *backupPolicyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root(BackupPolicyFieldID), req, resp)
}

// get returns the policy with the given ID, or nil if it does not exist. The cluster keeps
// returning deleted policies by ID, with a suffix added to the name. Since a policy can also
// be given such a name, the deletion is confirmed by listing: only a list that is not
// filtered by ID leaves deleted policies out.
func (r *backupPolicyResource) get(ctx context.Context, id string) (*models.ProtectionPolicyResponse, error) {
	got, err := r.client.V2.Policy.GetProtectionPolicyByID(
		policy.NewGetProtectionPolicyByIDParamsWithContext(ctx).WithID(id), nil)
	if err != nil {
		var apiErr *policy.GetProtectionPolicyByIDDefault
		if errors.As(err, &apiErr) && apiErr.IsCode(http.StatusNotFound) {
			return nil, nil
		}
		return nil, err
	}
	if got.Payload == nil {
		return nil, fmt.Errorf("the cluster returned an empty response for policy %s", id)
	}
	if got.Payload.Name == nil || !strings.HasSuffix(*got.Payload.Name, deletedPolicySuffix) {
		return got.Payload, nil
	}
	list, err := r.client.V2.Policy.GetProtectionPolicies(policy.NewGetProtectionPoliciesParamsWithContext(ctx), nil)
	if err != nil {
		return nil, err
	}
	if list.Payload == nil {
		return nil, errors.New("the cluster returned an empty policy list")
	}
	for _, p := range list.Payload.Policies {
		if p != nil && p.ID != nil && *p.ID == id {
			return got.Payload, nil
		}
	}
	return nil, nil
}

// ValidateConfig rejects combinations that the cluster rejects or, worse, accepts while
// dropping a schedule. Blocks may be unknown here (dynamic blocks); checks that depend on an
// unknown value are skipped.
func (r *backupPolicyResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	var cbs types.Bool
	var settings types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(BackupPolicyFieldIsCBSEnabled), &cbs)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root(BackupPolicyFieldBackupPolicy), &settings)...)
	if resp.Diagnostics.HasError() {
		return
	}
	regular := firstBlock(firstBlock(settings)[BackupPolicyFieldRegular])
	if regular == nil {
		return
	}

	regularPath := path.Root(BackupPolicyFieldBackupPolicy).AtListIndex(0).AtName(BackupPolicyFieldRegular).AtListIndex(0)
	reject := func(attribute, detail string) {
		resp.Diagnostics.AddAttributeError(regularPath.AtName(attribute), BackupPolicyErrInvalidConfig, detail)
	}
	isSet := func(block string) bool { return blockCount(regular[block]) > 0 }
	isUnset := func(block string) bool { return blockCount(regular[block]) == 0 }

	if (isSet(BackupPolicyFieldIncremental) || isSet(BackupPolicyFieldFull)) && isUnset(BackupPolicyFieldRetention) {
		reject(BackupPolicyFieldRetention, "A retention block is required with incremental or full.")
	}
	if isSet(BackupPolicyFieldFull) && cbs.ValueBool() {
		reject(BackupPolicyFieldFull, "With is_cbs_enabled = true the cluster drops the full schedule without an error. Use full_backups instead.")
	}
	if isSet(BackupPolicyFieldFullBackups) {
		if isSet(BackupPolicyFieldFull) {
			reject(BackupPolicyFieldFullBackups, "Set either full or full_backups, not both.")
		}
		if !cbs.IsUnknown() && !cbs.ValueBool() {
			reject(BackupPolicyFieldFullBackups, "Without is_cbs_enabled = true the cluster drops full_backups without an error. Set is_cbs_enabled = true.")
		}
		if isUnset(BackupPolicyFieldIncremental) && isUnset(BackupPolicyFieldFull) && isSet(BackupPolicyFieldRetention) {
			reject(BackupPolicyFieldRetention, "Remove this block: it applies to incremental backups, and full_backups has its own retention.")
		}
	}

	target, ok := regular[BackupPolicyFieldPrimaryBackupTarget].(types.Object)
	if !ok || !isKnown(target) {
		return
	}
	targetType, _ := target.Attributes()[BackupPolicyFieldTargetType].(types.String)
	archival := target.Attributes()[BackupPolicyFieldArchivalTargetSettings]
	switch {
	case targetType.ValueString() == targetTypeArchival && archival.IsNull():
		reject(BackupPolicyFieldPrimaryBackupTarget, "archival_target_settings is required when target_type is Archival.")
	case targetType.ValueString() == targetTypeLocal && !archival.IsNull():
		reject(BackupPolicyFieldPrimaryBackupTarget, "archival_target_settings applies only when target_type is Archival.")
	}
}

// blockCount returns the number of blocks in v, or -1 if it is unknown.
func blockCount(v attr.Value) int {
	l, ok := v.(types.List)
	if !ok || l.IsUnknown() {
		return -1
	}
	return len(l.Elements())
}

// firstBlock returns the contents of the first block in v, or nil if it is absent or unknown.
func firstBlock(v attr.Value) map[string]attr.Value {
	if blockCount(v) < 1 {
		return nil
	}
	o, ok := v.(types.List).Elements()[0].(types.Object)
	if !ok || !isKnown(o) {
		return nil
	}
	return o.Attributes()
}

// policySchema returns the cohesity_backup_policy schema. Names, types and nesting match
// the SDKv2 provider (v2.1.4), so existing configuration and state keep working:
// blocks limited to one stay list blocks, because a single nested block has a different
// state shape.
func policySchema() schema.Schema {
	return schema.Schema{
		Description: BackupPolicyDescResource,
		Attributes: attributes{
			BackupPolicyFieldID: schema.StringAttribute{
				Computed:      true,
				Description:   BackupPolicyDescID,
				PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
			},
			BackupPolicyFieldName: schema.StringAttribute{
				Required:    true,
				Description: BackupPolicyDescName,
			},
			BackupPolicyFieldDescription: optionalString(BackupPolicyDescDescription),
			BackupPolicyFieldDataLock:    optionalString(BackupPolicyDescDataLock, BackupPolicyLockModes...),
			BackupPolicyFieldVersion: schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: BackupPolicyDescVersion,
			},
			BackupPolicyFieldIsCBSEnabled: optionalBool(BackupPolicyDescIsCBSEnabled),
			BackupPolicyFieldLastModificationTimeUsecs: schema.Int64Attribute{
				Optional:    true,
				Computed:    true,
				Description: BackupPolicyDescLastModificationTimeUsecs,
			},
			BackupPolicyFieldSkipIntervalMins:                    optionalInt64(BackupPolicyDescSkipIntervalMins),
			BackupPolicyFieldEnableSmartLocalRetentionAdjustment: optionalBool(BackupPolicyDescEnableSmartLocalRetentionAdjustment),
		},
		Blocks: blocks{
			BackupPolicyFieldRetryOptions: optionalBlock(BackupPolicyDescRetryOptions, schema.NestedBlockObject{
				Attributes: attributes{
					BackupPolicyFieldRetries: schema.Int64Attribute{
						Optional:    true,
						Computed:    true,
						Default:     int64default.StaticInt64(defaultRetries),
						Description: BackupPolicyDescRetries,
					},
					BackupPolicyFieldRetryIntervalMins: schema.Int64Attribute{
						Optional:    true,
						Computed:    true,
						Default:     int64default.StaticInt64(defaultRetryIntervalMins),
						Description: BackupPolicyDescRetryIntervalMins,
					},
				},
			}),
			BackupPolicyFieldBackupPolicy: requiredBlock(BackupPolicyDescBackupPolicy, backupPolicyBlock()),
		},
	}
}

func backupPolicyBlock() schema.NestedBlockObject {
	return schema.NestedBlockObject{
		Blocks: blocks{
			BackupPolicyFieldRegular: requiredBlock(BackupPolicyDescRegular, schema.NestedBlockObject{
				Attributes: attributes{BackupPolicyFieldPrimaryBackupTarget: primaryBackupTargetAttribute()},
				Blocks: blocks{
					BackupPolicyFieldIncremental: optionalBlock(BackupPolicyDescIncremental, incrementalScheduleBlock()),
					BackupPolicyFieldFull:        optionalBlock(BackupPolicyDescFull, fullScheduleBlock()),
					BackupPolicyFieldFullBackups: optionalBlock(BackupPolicyDescFullBackups, schema.NestedBlockObject{
						Blocks: blocks{
							BackupPolicyFieldSchedule:  requiredBlock(BackupPolicyDescFullBackupsSchedule, fullScheduleBlock()),
							BackupPolicyFieldRetention: requiredBlock(BackupPolicyDescFullBackupsRetention, retentionBlock()),
						},
					}),
					BackupPolicyFieldRetention: optionalBlock(BackupPolicyDescRegularRetention, retentionBlock()),
				},
			}),
			BackupPolicyFieldLog: optionalBlock(BackupPolicyDescLog, schema.NestedBlockObject{
				Blocks: blocks{
					BackupPolicyFieldSchedule:  requiredBlock(BackupPolicyDescLogSchedule, logScheduleBlock()),
					BackupPolicyFieldRetention: requiredBlock(BackupPolicyDescLogRetention, retentionBlock()),
				},
			}),
			BackupPolicyFieldBMR: optionalBlock(BackupPolicyDescBMR, schema.NestedBlockObject{
				Blocks: blocks{
					BackupPolicyFieldSchedule:  requiredBlock(BackupPolicyDescBMRSchedule, fullScheduleBlock()),
					BackupPolicyFieldRetention: requiredBlock(BackupPolicyDescBMRRetention, retentionBlock()),
				},
			}),
			BackupPolicyFieldCDP: optionalBlock(BackupPolicyDescCDP, schema.NestedBlockObject{
				Blocks: blocks{
					BackupPolicyFieldRetention: requiredBlock(BackupPolicyDescCDPRetention, retentionBlockWithUnits(BackupPolicyCDPRetentionUnits...)),
				},
			}),
			BackupPolicyFieldStorageArraySnapshot: optionalBlock(BackupPolicyDescStorageArraySnapshot, schema.NestedBlockObject{
				Blocks: blocks{
					BackupPolicyFieldSchedule:  requiredBlock(BackupPolicyDescStorageArraySnapshotSchedule, incrementalScheduleBlock()),
					BackupPolicyFieldRetention: requiredBlock(BackupPolicyDescStorageArraySnapshotRetention, retentionBlock()),
				},
			}),
			BackupPolicyFieldRunTimeouts: schema.ListNestedBlock{
				Description: BackupPolicyDescRunTimeouts,
				NestedObject: schema.NestedBlockObject{
					Attributes: attributes{
						BackupPolicyFieldTimeoutMinutes: optionalInt64(BackupPolicyDescTimeoutMinutes),
						BackupPolicyFieldBackupType:     optionalString(BackupPolicyDescBackupType, BackupPolicyRunTimeoutBackupTypes...),
					},
				},
			},
		},
	}
}

// primaryBackupTargetAttribute is computed so that a target set outside Terraform shows up in
// state and is kept, instead of being planned for removal. A block could not do that.
func primaryBackupTargetAttribute() schema.Attribute {
	return schema.SingleNestedAttribute{
		Optional:      true,
		Computed:      true,
		Description:   BackupPolicyDescPrimaryBackupTarget,
		PlanModifiers: []planmodifier.Object{objectplanmodifier.UseStateForUnknown()},
		Attributes: attributes{
			BackupPolicyFieldTargetType: requiredEnum(BackupPolicyDescTargetType, BackupPolicyTargetTypes...),
			BackupPolicyFieldArchivalTargetSettings: schema.SingleNestedAttribute{
				Optional:    true,
				Description: BackupPolicyDescArchivalTargetSettings,
				Attributes:  attributes{BackupPolicyFieldTargetID: requiredPositive(BackupPolicyDescTargetID)},
			},
		},
	}
}

func retentionBlock() schema.NestedBlockObject {
	return retentionBlockWithUnits(BackupPolicyRetentionUnits...)
}

func retentionBlockWithUnits(units ...string) schema.NestedBlockObject {
	return schema.NestedBlockObject{
		Attributes: attributes{
			BackupPolicyFieldUnit:     requiredEnum(BackupPolicyDescRetentionUnit, units...),
			BackupPolicyFieldDuration: requiredPositive(BackupPolicyDescRetentionDuration),
		},
		Blocks: blocks{
			BackupPolicyFieldDataLockConfig: optionalBlock(BackupPolicyDescDataLockConfig, schema.NestedBlockObject{
				Attributes: attributes{
					BackupPolicyFieldMode:                       requiredEnum(BackupPolicyDescLockMode, BackupPolicyLockModes...),
					BackupPolicyFieldUnit:                       requiredEnum(BackupPolicyDescLockUnit, BackupPolicyRetentionUnits...),
					BackupPolicyFieldDuration:                   requiredPositive(BackupPolicyDescLockDuration),
					BackupPolicyFieldEnableWormOnExternalTarget: optionalBool(BackupPolicyDescEnableWormOnExternalTarget),
				},
			}),
		},
	}
}

func logScheduleBlock() schema.NestedBlockObject {
	return schema.NestedBlockObject{
		Attributes: attributes{BackupPolicyFieldUnit: requiredEnum(BackupPolicyDescScheduleUnit, BackupPolicyLogScheduleUnits...)},
		Blocks: blocks{
			BackupPolicyFieldMinuteSchedule: optionalBlock(BackupPolicyDescMinuteSchedule, frequencyBlock()),
			BackupPolicyFieldHourSchedule:   optionalBlock(BackupPolicyDescHourSchedule, frequencyBlock()),
		},
	}
}

func incrementalScheduleBlock() schema.NestedBlockObject {
	return schema.NestedBlockObject{
		Attributes: attributes{BackupPolicyFieldUnit: requiredEnum(BackupPolicyDescScheduleUnit, BackupPolicyIncrementalScheduleUnits...)},
		Blocks: blocks{
			BackupPolicyFieldMinuteSchedule: optionalBlock(BackupPolicyDescMinuteSchedule, frequencyBlock()),
			BackupPolicyFieldHourSchedule:   optionalBlock(BackupPolicyDescHourSchedule, frequencyBlock()),
			BackupPolicyFieldDaySchedule:    optionalBlock(BackupPolicyDescDaySchedule, frequencyBlock()),
			BackupPolicyFieldWeekSchedule:   optionalBlock(BackupPolicyDescWeekSchedule, weekScheduleBlock()),
			BackupPolicyFieldMonthSchedule:  optionalBlock(BackupPolicyDescMonthSchedule, monthScheduleBlock()),
			BackupPolicyFieldYearSchedule:   optionalBlock(BackupPolicyDescYearSchedule, yearScheduleBlock()),
		},
	}
}

// fullScheduleBlock also serves bmr. The API does not list ProtectOnce for BMR schedules,
// but v2.1.4 accepts it there, so rejecting it is left to the cluster.
func fullScheduleBlock() schema.NestedBlockObject {
	return schema.NestedBlockObject{
		Attributes: attributes{BackupPolicyFieldUnit: requiredEnum(BackupPolicyDescFullScheduleUnit, BackupPolicyFullScheduleUnits...)},
		Blocks: blocks{
			BackupPolicyFieldDaySchedule:   optionalBlock(BackupPolicyDescDaySchedule, frequencyBlock()),
			BackupPolicyFieldWeekSchedule:  optionalBlock(BackupPolicyDescWeekSchedule, weekScheduleBlock()),
			BackupPolicyFieldMonthSchedule: optionalBlock(BackupPolicyDescMonthSchedule, monthScheduleBlock()),
			BackupPolicyFieldYearSchedule:  optionalBlock(BackupPolicyDescYearSchedule, yearScheduleBlock()),
		},
	}
}

func frequencyBlock() schema.NestedBlockObject {
	return schema.NestedBlockObject{
		Attributes: attributes{BackupPolicyFieldFrequency: requiredPositive(BackupPolicyDescFrequency)},
	}
}

func weekScheduleBlock() schema.NestedBlockObject {
	return schema.NestedBlockObject{
		Attributes: attributes{
			BackupPolicyFieldDayOfWeek: schema.ListAttribute{
				Required:    true,
				ElementType: types.StringType,
				Description: BackupPolicyDescWeekScheduleDayOfWeek,
				Validators:  []validator.List{validDays()},
			},
		},
	}
}

func monthScheduleBlock() schema.NestedBlockObject {
	return schema.NestedBlockObject{
		Attributes: attributes{
			BackupPolicyFieldDayOfWeek: schema.ListAttribute{
				Optional:      true,
				Computed:      true,
				ElementType:   types.StringType,
				Description:   BackupPolicyDescMonthScheduleDayOfWeek,
				Validators:    []validator.List{validDays()},
				PlanModifiers: []planmodifier.List{unsetModifier{}},
			},
			BackupPolicyFieldWeekOfMonth: optionalString(BackupPolicyDescWeekOfMonth, BackupPolicyWeeksOfMonth...),
			BackupPolicyFieldDayOfMonth:  optionalInt64(BackupPolicyDescDayOfMonth),
		},
	}
}

func yearScheduleBlock() schema.NestedBlockObject {
	return schema.NestedBlockObject{
		Attributes: attributes{BackupPolicyFieldDayOfYear: requiredEnum(BackupPolicyDescDayOfYear, BackupPolicyDaysOfYear...)},
	}
}

func validDays() validator.List {
	return listvalidator.ValueStringsAre(stringvalidator.OneOf(
		BackupPolicyDaysOfWeek...))
}

// optionalBlock is a block that may appear at most once. The number of blocks is part of the
// description because generated docs list every block as optional.
func optionalBlock(description string, object schema.NestedBlockObject) schema.Block {
	return schema.ListNestedBlock{
		Description:  description + " At most one block.",
		NestedObject: object,
		Validators:   []validator.List{listvalidator.SizeAtMost(1)},
	}
}

// requiredBlock is a block that must appear exactly once.
func requiredBlock(description string, object schema.NestedBlockObject) schema.Block {
	return schema.ListNestedBlock{
		Description:  description + " Required: exactly one block.",
		NestedObject: object,
		Validators:   []validator.List{listvalidator.IsRequired(), listvalidator.SizeBetween(1, 1)},
	}
}

func requiredEnum(description string, values ...string) schema.Attribute {
	return schema.StringAttribute{
		Required:    true,
		Description: description,
		Validators:  []validator.String{stringvalidator.OneOf(values...)},
	}
}

func requiredPositive(description string) schema.Attribute {
	return schema.Int64Attribute{
		Required:    true,
		Description: description,
		Validators:  []validator.Int64{int64validator.AtLeast(1)},
	}
}

// The optional attributes below are also Computed so that unsetModifier can keep the zero
// values v2.1.4 stored for attributes that are not configured.

func optionalString(description string, values ...string) schema.Attribute {
	a := schema.StringAttribute{
		Optional:      true,
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.String{unsetModifier{}},
	}
	if len(values) > 0 {
		a.Validators = []validator.String{stringvalidator.OneOf(values...)}
	}
	return a
}

func optionalInt64(description string) schema.Attribute {
	return schema.Int64Attribute{
		Optional:      true,
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.Int64{unsetModifier{}},
	}
}

func optionalBool(description string) schema.Attribute {
	return schema.BoolAttribute{
		Optional:      true,
		Computed:      true,
		Description:   description,
		PlanModifiers: []planmodifier.Bool{unsetModifier{}},
	}
}

var (
	_ planmodifier.String = unsetModifier{}
	_ planmodifier.Int64  = unsetModifier{}
	_ planmodifier.Bool   = unsetModifier{}
	_ planmodifier.List   = unsetModifier{}
)

// unsetModifier plans attributes that are not configured. State written by v2.1.4 may hold
// "", 0, false or [] where nothing was configured; that value is kept, so upgrading plans
// no change. Any other prior value means the attribute was removed from the configuration
// and is planned as null, which clears it on the cluster.
type unsetModifier struct{}

func (unsetModifier) Description(context.Context) string {
	return "Clears the value when it is removed from the configuration."
}

func (m unsetModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (unsetModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	resp.PlanValue = types.StringNull()
	if req.StateValue.ValueString() == "" {
		resp.PlanValue = req.StateValue
	}
}

func (unsetModifier) PlanModifyInt64(_ context.Context, req planmodifier.Int64Request, resp *planmodifier.Int64Response) {
	if !req.ConfigValue.IsNull() {
		return
	}
	resp.PlanValue = types.Int64Null()
	if req.StateValue.ValueInt64() == 0 {
		resp.PlanValue = req.StateValue
	}
}

func (unsetModifier) PlanModifyBool(_ context.Context, req planmodifier.BoolRequest, resp *planmodifier.BoolResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	resp.PlanValue = types.BoolNull()
	if !req.StateValue.ValueBool() {
		resp.PlanValue = req.StateValue
	}
}

func (unsetModifier) PlanModifyList(ctx context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if !req.ConfigValue.IsNull() {
		return
	}
	resp.PlanValue = types.ListNull(req.PlanValue.ElementType(ctx))
	if len(req.StateValue.Elements()) == 0 {
		resp.PlanValue = req.StateValue
	}
}

// planClusterValues plans the attributes that the cluster may change on an update: they are
// unknown if anything else changes, and keep their value otherwise. The framework decides
// this before attribute plan modifiers run, and gets it wrong both ways: it misses updates
// that only remove an attribute (see unsetModifier), and plans one when only
// primary_backup_target is removed, which keeps its value.
func planClusterValues(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var computed []path.Path
	for _, name := range []string{BackupPolicyFieldVersion, BackupPolicyFieldLastModificationTimeUsecs} {
		attribute := path.Root(name)
		var configured, prior types.Int64
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, attribute, &configured)...)
		resp.Diagnostics.Append(req.State.GetAttribute(ctx, attribute, &prior)...)
		if configured.IsNull() {
			computed = append(computed, attribute)
			resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, attribute, prior)...)
		}
	}
	if resp.Diagnostics.HasError() || resp.Plan.Raw.Equal(req.State.Raw) {
		return
	}
	for _, attribute := range computed {
		resp.Diagnostics.Append(resp.Plan.SetAttribute(ctx, attribute, types.Int64Unknown())...)
	}
}

// toAPI builds the request that creates the policy.
func (m BackupPolicyModel) toAPI(ctx context.Context) (*models.ProtectionPolicyRequest, diag.Diagnostics) {
	req := &models.ProtectionPolicyRequest{}
	diags := m.applyTo(ctx, &req.ProtectionPolicy)
	return req, diags
}

// applyTo overwrites the settings managed by this resource and leaves the rest of p alone.
// An update must start from the policy read from the cluster: a PUT replaces the whole
// policy, and this resource does not cover replication and archival targets, extended
// retention or blackout windows.
func (m BackupPolicyModel) applyTo(ctx context.Context, p *models.ProtectionPolicy) diag.Diagnostics {
	e := &expander{ctx: ctx}

	p.Name = stringPointer(m.Name)
	p.Description = stringPointer(m.Description)
	p.DataLock = nonEmptyString(m.DataLock)
	p.IsCBSEnabled = boolPointer(m.IsCBSEnabled)
	// A policy read from the cluster has a non-nil (possibly empty) fullBackups only when it is
	// stored with multiple schedules. The cluster never returns isCBSEnabled, and an update
	// without it converts such a policy to a single schedule and drops fullBackups.
	if p.BackupPolicy != nil && p.BackupPolicy.Regular != nil && p.BackupPolicy.Regular.FullBackups != nil {
		enabled := true
		p.IsCBSEnabled = &enabled
	}
	// The cluster derives the version from isCBSEnabled and rejects an update whose version
	// does not match.
	p.Version = nil
	// 0 is what v2.1.4 stored when this was not configured, and it never sent it.
	p.SkipIntervalMins = e.nonZeroInt32(BackupPolicyFieldSkipIntervalMins, m.SkipIntervalMins)
	p.EnableSmartLocalRetentionAdjustment = boolPointer(m.EnableSmartLocalRetentionAdjustment)
	if v := int64Pointer(m.LastModificationTimeUsecs); v != nil && *v != 0 {
		p.LastModificationTimeUsecs = v
	}

	p.RetryOptions = nil
	if r, ok := single(m.RetryOptions); ok {
		p.RetryOptions = &models.RetryOptions{
			Retries:           e.int32(BackupPolicyFieldRetries, r.Retries),
			RetryIntervalMins: e.int32(BackupPolicyFieldRetryIntervalMins, r.RetryIntervalMins),
		}
	}

	var primaryTarget *models.PrimaryBackupTarget
	if p.BackupPolicy != nil && p.BackupPolicy.Regular != nil {
		primaryTarget = p.BackupPolicy.Regular.PrimaryBackupTarget
	}
	p.BackupPolicy = e.backupPolicy(m.BackupPolicy)
	if p.BackupPolicy != nil && p.BackupPolicy.Regular != nil {
		p.BackupPolicy.Regular.PrimaryBackupTarget = e.primaryBackupTarget(m.BackupPolicy[0].Regular[0].PrimaryBackupTarget, primaryTarget)
	}
	return e.diags
}

// primaryBackupTarget returns current, with its unmanaged settings such as tiering, unless v
// names a different target.
func (e *expander) primaryBackupTarget(v types.Object, current *models.PrimaryBackupTarget) *models.PrimaryBackupTarget {
	if !isKnown(v) {
		return current
	}
	var m BackupPolicyPrimaryBackupTarget
	e.diags.Append(v.As(e.ctx, &m, basetypes.ObjectAsOptions{})...)
	target := &models.PrimaryBackupTarget{TargetType: stringPointer(m.TargetType)}
	if m.ArchivalTargetSettings == nil {
		return target
	}
	id := m.ArchivalTargetSettings.TargetID
	if current != nil && current.ArchivalTargetSettings != nil && current.ArchivalTargetSettings.TargetID != nil &&
		*current.ArchivalTargetSettings.TargetID == id.ValueInt64() {
		return current
	}
	target.ArchivalTargetSettings = &models.PrimaryArchivalTarget{TargetID: int64Pointer(id)}
	return target
}

// expander collects diagnostics while building API objects. Its methods take the list a
// block is stored in and return nil when the block is absent.
type expander struct {
	ctx   context.Context
	diags diag.Diagnostics
}

func (e *expander) backupPolicy(b []BackupPolicySettings) *models.BackupPolicy {
	m, ok := single(b)
	if !ok {
		return nil
	}
	p := &models.BackupPolicy{
		Regular:     e.regular(m.Regular),
		RunTimeouts: make([]*models.CancellationTimeoutParams, 0, len(m.RunTimeouts)),
	}
	if l, ok := single(m.Log); ok {
		p.Log = &models.LogBackupPolicy{Schedule: e.logSchedule(l.Schedule), Retention: e.retention(l.Retention)}
	}
	if b, ok := single(m.BMR); ok {
		p.Bmr = &models.BmrBackupPolicy{
			Schedule:  (*models.BmrSchedule)(e.fullSchedule(b.Schedule)),
			Retention: e.retention(b.Retention),
		}
	}
	if c, ok := single(m.CDP); ok {
		p.Cdp = &models.CdpBackupPolicy{Retention: e.cdpRetention(c.Retention)}
	}
	if s, ok := single(m.StorageArraySnapshot); ok {
		p.StorageArraySnapshot = &models.StorageArraySnapshotBackupPolicy{
			Schedule:  (*models.StorageArraySnapshotSchedule)(e.incrementalSchedule(s.Schedule)),
			Retention: e.retention(s.Retention),
		}
	}
	for _, t := range m.RunTimeouts {
		p.RunTimeouts = append(p.RunTimeouts, &models.CancellationTimeoutParams{
			TimeoutMins: int64Pointer(t.TimeoutMinutes),
			BackupType:  nonEmptyString(t.BackupType),
		})
	}
	return p
}

func (e *expander) regular(b []BackupPolicyRegular) *models.RegularBackupPolicy {
	m, ok := single(b)
	if !ok {
		return nil
	}
	r := &models.RegularBackupPolicy{Retention: e.retention(m.Retention)}
	if s := e.incrementalSchedule(m.Incremental); s != nil {
		r.Incremental = &models.IncrementalBackupPolicy{Schedule: s}
	}
	if s := e.fullSchedule(m.Full); s != nil {
		r.Full = &models.FullBackupPolicy{Schedule: s}
	}
	for _, f := range m.FullBackups {
		r.FullBackups = append(r.FullBackups, &models.FullScheduleAndRetention{
			Schedule:  e.fullSchedule(f.Schedule),
			Retention: e.retention(f.Retention),
		})
	}
	return r
}

func (e *expander) retention(b []BackupPolicyRetention) *models.Retention {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.Retention{
		Unit:           stringPointer(m.Unit),
		Duration:       int64Pointer(m.Duration),
		DataLockConfig: e.dataLockConfig(m.DataLockConfig),
	}
}

func (e *expander) cdpRetention(b []BackupPolicyRetention) *models.CdpRetention {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.CdpRetention{
		Unit:           stringPointer(m.Unit),
		Duration:       e.int32(BackupPolicyFieldDuration, m.Duration),
		DataLockConfig: e.dataLockConfig(m.DataLockConfig),
	}
}

func (e *expander) dataLockConfig(b []BackupPolicyDataLockConfig) *models.DataLockConfig {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.DataLockConfig{
		Mode:                       stringPointer(m.Mode),
		Unit:                       stringPointer(m.Unit),
		Duration:                   int64Pointer(m.Duration),
		EnableWormOnExternalTarget: boolPointer(m.EnableWormOnExternalTarget),
	}
}

func (e *expander) logSchedule(b []BackupPolicyLogSchedule) *models.LogSchedule {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.LogSchedule{
		Unit:           stringPointer(m.Unit),
		MinuteSchedule: e.minuteSchedule(m.MinuteSchedule),
		HourSchedule:   e.hourSchedule(m.HourSchedule),
	}
}

func (e *expander) incrementalSchedule(b []BackupPolicyIncrementalSchedule) *models.IncrementalSchedule {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.IncrementalSchedule{
		Unit:           stringPointer(m.Unit),
		MinuteSchedule: e.minuteSchedule(m.MinuteSchedule),
		HourSchedule:   e.hourSchedule(m.HourSchedule),
		DaySchedule:    e.daySchedule(m.DaySchedule),
		WeekSchedule:   e.weekSchedule(m.WeekSchedule),
		MonthSchedule:  e.monthSchedule(m.MonthSchedule),
		YearSchedule:   e.yearSchedule(m.YearSchedule),
	}
}

func (e *expander) fullSchedule(b []BackupPolicyFullSchedule) *models.FullSchedule {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.FullSchedule{
		Unit:          stringPointer(m.Unit),
		DaySchedule:   e.daySchedule(m.DaySchedule),
		WeekSchedule:  e.weekSchedule(m.WeekSchedule),
		MonthSchedule: e.monthSchedule(m.MonthSchedule),
		YearSchedule:  e.yearSchedule(m.YearSchedule),
	}
}

func (e *expander) minuteSchedule(b []BackupPolicyFrequency) *models.MinuteSchedule {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.MinuteSchedule{FrequencySchedule: models.FrequencySchedule{Frequency: int64Pointer(m.Frequency)}}
}

func (e *expander) hourSchedule(b []BackupPolicyFrequency) *models.HourSchedule {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.HourSchedule{FrequencySchedule: models.FrequencySchedule{Frequency: int64Pointer(m.Frequency)}}
}

func (e *expander) daySchedule(b []BackupPolicyFrequency) *models.DaySchedule {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.DaySchedule{FrequencySchedule: models.FrequencySchedule{Frequency: int64Pointer(m.Frequency)}}
}

func (e *expander) weekSchedule(b []BackupPolicyWeekSchedule) *models.WeekSchedule {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.WeekSchedule{DayOfWeek: e.strings(m.DayOfWeek)}
}

func (e *expander) monthSchedule(b []BackupPolicyMonthSchedule) *models.MonthSchedule {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.MonthSchedule{
		DayOfWeek:   e.strings(m.DayOfWeek),
		WeekOfMonth: nonEmptyString(m.WeekOfMonth),
		DayOfMonth:  e.nonZeroInt32(BackupPolicyFieldDayOfMonth, m.DayOfMonth),
	}
}

func (e *expander) yearSchedule(b []BackupPolicyYearSchedule) *models.YearSchedule {
	m, ok := single(b)
	if !ok {
		return nil
	}
	return &models.YearSchedule{DayOfYear: stringPointer(m.DayOfYear)}
}

// strings returns nil for an empty list. v2.1.4 sent [], on which the cluster fails with an
// internal error: it reads the first day of any dayOfWeek list in a month schedule.
func (e *expander) strings(v types.List) []string {
	if len(v.Elements()) == 0 {
		return nil
	}
	var s []string
	e.diags.Append(v.ElementsAs(e.ctx, &s, false)...)
	return s
}

func (e *expander) int32(attribute string, v types.Int64) *int32 {
	if v.IsNull() || v.IsUnknown() {
		return nil
	}
	n := v.ValueInt64()
	if n < math.MinInt32 || n > math.MaxInt32 {
		e.diags.AddError(BackupPolicyErrOutOfRange,
			fmt.Sprintf("%s must be between %d and %d, got %d.", attribute, math.MinInt32, math.MaxInt32, n))
		return nil
	}
	i := int32(n)
	return &i
}

func (e *expander) nonZeroInt32(attribute string, v types.Int64) *int32 {
	if v.ValueInt64() == 0 {
		return nil
	}
	return e.int32(attribute, v)
}

// single returns the only element of a block that may appear at most once.
func single[T any](b []T) (T, bool) {
	if len(b) == 0 {
		var zero T
		return zero, false
	}
	return b[0], true
}

// The framework's Value*Pointer methods return a pointer to the zero value for unknown
// values; these return nil, so an unknown value is never sent.

func stringPointer(v types.String) *string {
	if v.IsUnknown() {
		return nil
	}
	return v.ValueStringPointer()
}

func nonEmptyString(v types.String) *string {
	if v.ValueString() == "" {
		return nil
	}
	return v.ValueStringPointer()
}

func int64Pointer(v types.Int64) *int64 {
	if v.IsUnknown() {
		return nil
	}
	return v.ValueInt64Pointer()
}

func boolPointer(v types.Bool) *bool {
	if v.IsUnknown() {
		return nil
	}
	return v.ValueBoolPointer()
}

// fromAPI replaces m with the policy returned by the cluster. The values m holds on entry
// (prior state) decide between null and the zero value where the API makes no difference:
// Terraform does, and would otherwise report a change.
func (m *BackupPolicyModel) fromAPI(ctx context.Context, p *models.ProtectionPolicyResponse) diag.Diagnostics {
	f := &flattener{ctx: ctx}
	importing := m.Name.IsNull()

	if p.ID != nil {
		m.ID = types.StringValue(*p.ID)
	}
	m.Name = types.StringPointerValue(p.Name)
	m.Description = stringValue(p.Description, m.Description)
	// The cluster ignores a configured version, so that value is kept. It treats a policy
	// without a version as version 0.
	if !isKnown(m.Version) {
		m.Version = int64Value(p.Version, types.Int64Value(0))
	}
	// The cluster does not return these three, so the value in state is kept.
	if p.DataLock != nil || !isKnown(m.DataLock) {
		m.DataLock = stringValue(p.DataLock, m.DataLock)
	}
	if p.SkipIntervalMins != nil || !isKnown(m.SkipIntervalMins) {
		m.SkipIntervalMins = int64Value(p.SkipIntervalMins, m.SkipIntervalMins)
	}
	if p.IsCBSEnabled != nil || !isKnown(m.IsCBSEnabled) {
		m.IsCBSEnabled = boolValue(p.IsCBSEnabled, m.IsCBSEnabled)
	}
	// full_backups cannot be configured without is_cbs_enabled = true.
	if importing && p.BackupPolicy != nil && p.BackupPolicy.Regular != nil && len(p.BackupPolicy.Regular.FullBackups) > 0 {
		m.IsCBSEnabled = types.BoolValue(true)
	}
	m.LastModificationTimeUsecs = int64Value(p.LastModificationTimeUsecs, m.LastModificationTimeUsecs)
	m.EnableSmartLocalRetentionAdjustment = boolValue(p.EnableSmartLocalRetentionAdjustment, m.EnableSmartLocalRetentionAdjustment)
	m.RetryOptions = retryOptions(p.RetryOptions, m.RetryOptions)
	m.BackupPolicy = f.backupPolicy(p.BackupPolicy, m.BackupPolicy)
	return f.diags
}

// flattener collects diagnostics while building the model. Its methods take the API object
// and the prior value of the block, and return nil when the API object is absent.
type flattener struct {
	ctx   context.Context
	diags diag.Diagnostics
}

// retryOptions leaves the block out when it is not in prior state and the cluster only
// reports the defaults: a block cannot be computed, so storing it would plan its removal
// on every run.
func retryOptions(r *models.RetryOptions, prior []BackupPolicyRetryOptions) []BackupPolicyRetryOptions {
	if r == nil {
		return nil
	}
	isDefault := (r.Retries == nil || *r.Retries == defaultRetries) &&
		(r.RetryIntervalMins == nil || *r.RetryIntervalMins == defaultRetryIntervalMins)
	if len(prior) == 0 && isDefault {
		return nil
	}
	return []BackupPolicyRetryOptions{{
		Retries:           int32Value(r.Retries),
		RetryIntervalMins: int32Value(r.RetryIntervalMins),
	}}
}

func (f *flattener) backupPolicy(p *models.BackupPolicy, prior []BackupPolicySettings) []BackupPolicySettings {
	if p == nil {
		return nil
	}
	was := at(prior, 0)
	m := BackupPolicySettings{Regular: f.regular(p.Regular, was.Regular)}
	if p.Log != nil {
		was := at(was.Log, 0)
		m.Log = []BackupPolicyLog{{
			Schedule:  logSchedule(p.Log.Schedule),
			Retention: retention(p.Log.Retention, was.Retention),
		}}
	}
	if p.Bmr != nil {
		was := at(was.BMR, 0)
		m.BMR = []BackupPolicyBMR{{
			Schedule:  f.fullSchedule((*models.FullSchedule)(p.Bmr.Schedule), was.Schedule),
			Retention: retention(p.Bmr.Retention, was.Retention),
		}}
	}
	if p.Cdp != nil {
		was := at(was.CDP, 0)
		m.CDP = []BackupPolicyCDP{{Retention: cdpRetention(p.Cdp.Retention, was.Retention)}}
	}
	if p.StorageArraySnapshot != nil {
		was := at(was.StorageArraySnapshot, 0)
		m.StorageArraySnapshot = []BackupPolicyStorageArraySnapshot{{
			Schedule:  f.incrementalSchedule((*models.IncrementalSchedule)(p.StorageArraySnapshot.Schedule), was.Schedule),
			Retention: retention(p.StorageArraySnapshot.Retention, was.Retention),
		}}
	}
	for i, t := range p.RunTimeouts {
		if t == nil {
			continue
		}
		was := at(was.RunTimeouts, i)
		m.RunTimeouts = append(m.RunTimeouts, BackupPolicyRunTimeout{
			TimeoutMinutes: int64Value(t.TimeoutMins, was.TimeoutMinutes),
			BackupType:     stringValue(t.BackupType, was.BackupType),
		})
	}
	return []BackupPolicySettings{m}
}

func (f *flattener) regular(r *models.RegularBackupPolicy, prior []BackupPolicyRegular) []BackupPolicyRegular {
	if r == nil {
		return nil
	}
	was := at(prior, 0)
	m := BackupPolicyRegular{
		Retention:           retention(r.Retention, was.Retention),
		PrimaryBackupTarget: f.primaryBackupTarget(r.PrimaryBackupTarget, was.PrimaryBackupTarget),
	}
	if r.Incremental != nil {
		m.Incremental = f.incrementalSchedule(r.Incremental.Schedule, was.Incremental)
	}
	if r.Full != nil {
		m.Full = f.fullSchedule(r.Full.Schedule, was.Full)
	}
	for i, b := range r.FullBackups {
		if b == nil {
			continue
		}
		was := at(was.FullBackups, i)
		m.FullBackups = append(m.FullBackups, BackupPolicyFullBackup{
			Schedule:  f.fullSchedule(b.Schedule, was.Schedule),
			Retention: retention(b.Retention, was.Retention),
		})
	}
	return []BackupPolicyRegular{m}
}

// primaryBackupTarget keeps a configured Local target, which the cluster stores and returns
// as no target.
func (f *flattener) primaryBackupTarget(t *models.PrimaryBackupTarget, prior types.Object) types.Object {
	if t == nil || t.TargetType == nil {
		if targetType, ok := prior.Attributes()[BackupPolicyFieldTargetType].(types.String); ok && targetType.ValueString() == targetTypeLocal {
			return prior
		}
		return types.ObjectNull(primaryBackupTargetTypes)
	}
	m := BackupPolicyPrimaryBackupTarget{TargetType: types.StringValue(*t.TargetType)}
	if t.ArchivalTargetSettings != nil {
		m.ArchivalTargetSettings = &BackupPolicyArchivalTargetSettings{TargetID: types.Int64PointerValue(t.ArchivalTargetSettings.TargetID)}
	}
	target, diags := types.ObjectValueFrom(f.ctx, primaryBackupTargetTypes, m)
	f.diags.Append(diags...)
	return target
}

func retention(r *models.Retention, prior []BackupPolicyRetention) []BackupPolicyRetention {
	if r == nil {
		return nil
	}
	return []BackupPolicyRetention{{
		Unit:           types.StringPointerValue(r.Unit),
		Duration:       types.Int64PointerValue(r.Duration),
		DataLockConfig: dataLockConfig(r.DataLockConfig, at(prior, 0).DataLockConfig),
	}}
}

func cdpRetention(r *models.CdpRetention, prior []BackupPolicyRetention) []BackupPolicyRetention {
	if r == nil {
		return nil
	}
	return []BackupPolicyRetention{{
		Unit:           types.StringPointerValue(r.Unit),
		Duration:       int32Value(r.Duration),
		DataLockConfig: dataLockConfig(r.DataLockConfig, at(prior, 0).DataLockConfig),
	}}
}

func dataLockConfig(c *models.DataLockConfig, prior []BackupPolicyDataLockConfig) []BackupPolicyDataLockConfig {
	if c == nil {
		return nil
	}
	return []BackupPolicyDataLockConfig{{
		Mode:                       types.StringPointerValue(c.Mode),
		Unit:                       types.StringPointerValue(c.Unit),
		Duration:                   types.Int64PointerValue(c.Duration),
		EnableWormOnExternalTarget: boolValue(c.EnableWormOnExternalTarget, at(prior, 0).EnableWormOnExternalTarget),
	}}
}

func logSchedule(s *models.LogSchedule) []BackupPolicyLogSchedule {
	if s == nil {
		return nil
	}
	return []BackupPolicyLogSchedule{{
		Unit:           types.StringPointerValue(s.Unit),
		MinuteSchedule: minuteSchedule(s.MinuteSchedule),
		HourSchedule:   hourSchedule(s.HourSchedule),
	}}
}

func (f *flattener) incrementalSchedule(s *models.IncrementalSchedule, prior []BackupPolicyIncrementalSchedule) []BackupPolicyIncrementalSchedule {
	if s == nil {
		return nil
	}
	return []BackupPolicyIncrementalSchedule{{
		Unit:           types.StringPointerValue(s.Unit),
		MinuteSchedule: minuteSchedule(s.MinuteSchedule),
		HourSchedule:   hourSchedule(s.HourSchedule),
		DaySchedule:    daySchedule(s.DaySchedule),
		WeekSchedule:   f.weekSchedule(s.WeekSchedule, at(prior, 0).WeekSchedule),
		MonthSchedule:  f.monthSchedule(s.MonthSchedule, at(prior, 0).MonthSchedule),
		YearSchedule:   yearSchedule(s.YearSchedule),
	}}
}

func (f *flattener) fullSchedule(s *models.FullSchedule, prior []BackupPolicyFullSchedule) []BackupPolicyFullSchedule {
	if s == nil {
		return nil
	}
	return []BackupPolicyFullSchedule{{
		Unit:          types.StringPointerValue(s.Unit),
		DaySchedule:   daySchedule(s.DaySchedule),
		WeekSchedule:  f.weekSchedule(s.WeekSchedule, at(prior, 0).WeekSchedule),
		MonthSchedule: f.monthSchedule(s.MonthSchedule, at(prior, 0).MonthSchedule),
		YearSchedule:  yearSchedule(s.YearSchedule),
	}}
}

func minuteSchedule(s *models.MinuteSchedule) []BackupPolicyFrequency {
	if s == nil {
		return nil
	}
	return []BackupPolicyFrequency{{Frequency: types.Int64PointerValue(s.Frequency)}}
}

func hourSchedule(s *models.HourSchedule) []BackupPolicyFrequency {
	if s == nil {
		return nil
	}
	return []BackupPolicyFrequency{{Frequency: types.Int64PointerValue(s.Frequency)}}
}

func daySchedule(s *models.DaySchedule) []BackupPolicyFrequency {
	if s == nil {
		return nil
	}
	return []BackupPolicyFrequency{{Frequency: types.Int64PointerValue(s.Frequency)}}
}

func (f *flattener) weekSchedule(s *models.WeekSchedule, prior []BackupPolicyWeekSchedule) []BackupPolicyWeekSchedule {
	if s == nil {
		return nil
	}
	return []BackupPolicyWeekSchedule{{DayOfWeek: f.stringList(s.DayOfWeek, at(prior, 0).DayOfWeek)}}
}

func (f *flattener) monthSchedule(s *models.MonthSchedule, prior []BackupPolicyMonthSchedule) []BackupPolicyMonthSchedule {
	if s == nil {
		return nil
	}
	was := at(prior, 0)
	return []BackupPolicyMonthSchedule{{
		DayOfWeek:   f.stringList(s.DayOfWeek, was.DayOfWeek),
		WeekOfMonth: stringValue(s.WeekOfMonth, was.WeekOfMonth),
		DayOfMonth:  int64Value(s.DayOfMonth, was.DayOfMonth),
	}}
}

func yearSchedule(s *models.YearSchedule) []BackupPolicyYearSchedule {
	if s == nil {
		return nil
	}
	return []BackupPolicyYearSchedule{{DayOfYear: types.StringPointerValue(s.DayOfYear)}}
}

// at returns element i of a prior block list, or the zero model (all attributes null).
func at[T any](prior []T, i int) T {
	if i >= len(prior) {
		var zero T
		return zero
	}
	return prior[i]
}

func int32Value(v *int32) types.Int64 {
	if v == nil {
		return types.Int64Null()
	}
	return types.Int64Value(int64(*v))
}

// The functions below are for attributes without a default. They return the API value when it
// is not zero. An absent or zero API value becomes null, unless prior state shows that the
// attribute was set or that v2.1.4 stored a zero for it.

func stringValue(v *string, prior types.String) types.String {
	if v != nil && *v != "" {
		return types.StringValue(*v)
	}
	if isKnown(prior) && (prior.ValueString() == "" || v != nil) {
		return types.StringValue("")
	}
	return types.StringNull()
}

func int64Value[T int32 | int64](v *T, prior types.Int64) types.Int64 {
	if v != nil && *v != 0 {
		return types.Int64Value(int64(*v))
	}
	if isKnown(prior) && (prior.ValueInt64() == 0 || v != nil) {
		return types.Int64Value(0)
	}
	return types.Int64Null()
}

func boolValue(v *bool, prior types.Bool) types.Bool {
	if v != nil && *v {
		return types.BoolValue(true)
	}
	if isKnown(prior) && (!prior.ValueBool() || v != nil) {
		return types.BoolValue(false)
	}
	return types.BoolNull()
}

func (f *flattener) stringList(v []string, prior types.List) types.List {
	if len(v) == 0 && !isKnown(prior) {
		return types.ListNull(types.StringType)
	}
	if v == nil {
		v = []string{}
	}
	list, diags := types.ListValueFrom(f.ctx, types.StringType, v)
	f.diags.Append(diags...)
	return list
}

func isKnown(v interface {
	IsNull() bool
	IsUnknown() bool
}) bool {
	return !v.IsNull() && !v.IsUnknown()
}

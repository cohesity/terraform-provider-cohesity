---
report: 003
date: 2026-12-15 12:32
revised: 2026-12-15 13:21 (re-planned for a single-release delivery)
branch: feature/plugin-framework-migration
current_release: v2.1.4 (terraform-plugin-sdk/v2 v2.34.0, protocol 5; tagged 2026-11-09 = master). Earlier drafts said v2.1.3; state-compatibility baselines use v2.1.4.
target_release: v3.0.0 — the only release containing the migration
target_stack: terraform-plugin-framework v1.19.0 (+ validators v0.19.0, timeouts v0.7.0, nettypes v0.3.0, testing v1.16.0, log v0.11.0)
note: Written from first principles against the current code base. Earlier migration documents in `migration-research/` were intentionally not consulted.
---

# Report 3 — Migration Effort: `terraform-plugin-sdk/v2` → `terraform-plugin-framework` (single release)

## 1. Executive summary

| Item | Value |
|------|-------|
| Constraint | The complete migration ships in **one release**. No intermediate public releases, no SDKv2/Framework mux in any shipped binary. |
| Target release | **v3.0.0**. Because practitioners jump straight from v2.1.3 to the Framework build, all deliberate breaking changes are batched into this one major release, and every unavoidable behaviour change is documented in a single upgrade guide. |
| Scope | 1 provider, **12 resources**, 0 data sources; 4 275 LOC resource code, 2 485 LOC service layer, 208 LOC utils, 500 LOC tests |
| SDKv2 surface to rewrite | 153 `d.Get`, 90 `d.Set`, 38 `GetOk/HasChange/GetChange/Partial`, 24 nested `schema.Resource` elements, 38 `MaxItems: 1` blocks, 31 `Default`s, 36 `ValidateFunc`s, 3 `DiffSuppressFunc`s, 1 `ForceNew`, 4 `EnvDefaultFunc`s, 11 importers; 8 service/util functions take `*schema.ResourceData` directly |
| Delivery approach | **Big-bang rewrite on a long-lived feature branch**, done in internal milestones (waves of resources), with the v2.1.x line frozen except for security hotfixes. Every resource is checked for state compatibility against v2.1.3 as it lands. Then a dedicated **integration and stabilisation window** before a single GA. |
| Effort, Scenario A (like-for-like port only) | **≈ 67 person-days** likely, incl. 15 % contingency (range 55–85) |
| Effort, Scenario B (port + single Cohesity SDK + security fixes, **recommended**) | **≈ 110 person-days** likely, incl. 25 % contingency (range 90–135). That is ~5.5 person-months: **about 13 calendar weeks with 2 engineers**, or about 10 weeks with 3. |
| Hard prerequisites | Go ≥ 1.25 (framework `go 1.25.0`, testing `go 1.25.8`), so the repo moves to Go 1.26/1.27 first. You also need an acceptance-test environment (Cohesity cluster, vCenter, NetApp, GCP project, NGCE nodes) available **from week 1**. |
| Biggest risks | (1) All regressions surface in one release, so the state-compatibility gate and the stabilisation window are mandatory. (2) The Framework enforces strict plan/apply consistency and null-vs-empty semantics that SDKv2 silently tolerated, and current Read/Update code violates this in ≥ 6 resources. (3) `cohesity_backup_policy` has 67 attributes over 6 nesting levels. (4) `cohesity_ngce_cluster` uses SSH, runs multi-hour operations, and is hard to test. (5) A long-lived branch drifts from `main`. |

### Single-release consequences (vs. a phased plan)

| Topic | Effect of the single-release constraint |
|-------|------------------------------------------|
| Mux | Not needed in the shipped binary. State-compatibility tests use the published v2.1.3 provider (`ExternalProviders`) as the "before" step, so no mux is needed in development either. **Removes `terraform-plugin-mux` and `terraform-plugin-sdk/v2` from the release `go.mod`.** |
| Breaking changes | No v2.x release can carry deprecation warnings ahead of time. Each breaking item is either **included** in v3.0.0 with a clear upgrade-guide entry, **softened** so it only affects new or invalid configurations, or **deferred** (deprecated now, removed in a later major). See §7.1. |
| Feedback loop | No real-user feedback until GA. Compensate with state-compat tests on every example, an upgrade rehearsal on real workspaces, an optional public pre-release (`v3.0.0-rc.N`, which version constraints don't select by default) and a tested rollback path to v2.1.3. |
| Code freeze | Feature work on the SDKv2 code base stops for the duration (~13 weeks). Security fixes go to a `release/v2.1.x` maintenance branch and are forward-ported to the migration branch. |
| Protocol | Switch to plugin protocol 6 in the same release (Terraform ≥ 1.0), because v3.0.0 is a major release anyway. Staying on protocol 5 is a zero-effort alternative if Terraform < 1.0 users must be supported. |
| Contingency | Raised from 20 % to 25 % (Scenario B), because integration risk is concentrated at the end. |

---

## 2. Current-state inventory

### 2.1 Provider

| Attribute | SDKv2 definition | Framework constraint | Migration |
|-----------|------------------|----------------------|-----------|
| `cluster_vip` | `Required`, `DefaultFunc: EnvDefaultFunc("COHESITY_IP")` | Provider schemas support neither `Default` nor `DefaultFunc`; a `Required` attribute must appear in config | `Optional`; in `Configure` fall back to `os.Getenv("COHESITY_IP")`; error diagnostic if both empty |
| `cluster_username` | `Required`, env `COHESITY_USERNAME` | same | same |
| `cluster_password` | `Required`, `Sensitive`, env `COHESITY_PASSWORD` | same | same (`Sensitive: true`) |
| `support_password` | `Optional`, `Sensitive` | none | 1:1. Gets a `DeprecationMessage` once SSH is removed (ignored, not rejected) |
| `cluster_domain` | `Optional`, `Default: "LOCAL"` | No provider-level defaults | `Optional`; apply `"LOCAL"` in `Configure` |
| (new) `ca_certificate`, `tls_server_name`, `insecure_skip_verify` | none | none | New optional attributes (TLS, see BC-05) |
| Configure | `ConfigureContextFunc` returns `utils.Config` (credentials only) | `resp.ResourceData = client` | Build **one authenticated client** here (token cached) instead of every CRUD function re-authenticating |

### 2.2 Resources

| Resource | LOC (resource + helpers) | Attrs | Nested `schema.Resource` | `MaxItems:1` | Defaults | Validators | DiffSuppress | Sets | Sensitive | Computed | Importer | API style today |
|----------|------:|----:|----:|----:|----:|----:|----:|----:|----:|----:|:--:|-----|
| `cohesity_backup_policy` | 700 + 846 | 67 | 20 | 35 | 3 | 17 | – | – | – | – | **no** | go-sdk v2 |
| `cohesity_ngce_cluster` | 469 + 570 | 17 | 1 | – | – | 8 | 1 | – | – | 3 (`node_ip_map`) | yes | SSH + raw HTTP + go-sdk v2 |
| `cohesity_job_vmware` | 491 + 23 | 14 | – | – | 6 | – | – | 2 | – | – | yes | mgmt SDK + go-sdk v2 |
| `cohesity_configure_notification_rules` | 259 + 291 | 16 | 2 | – | 5 (2 ineffective, on list elements) | 4 | – | – | – | – | yes | raw HTTP v1 + v2 |
| `cohesity_configure_snmp` | 190 + 169 | 12 | 1 (×3 uses) | 3 | 3 | – | – | – | 2 | – | yes | go-sdk v2 |
| `cohesity_source_vmware` | 306 | 11 | – | – | 8 | – | – | – | 2 | – | yes | mgmt SDK |
| `cohesity_source_netapp` | 184 + 138 | 11 | – | – | 1 | 4 | – | – | 2 | – | yes | go-sdk v2 + raw HTTP |
| `cohesity_syslog_server` | 153 + 92 | 8 | – | – | 1 | 3 | – | – | – | – | yes | raw HTTP v2 + go-sdk v2 |
| `cohesity_configure_smtp` | 133 + 53 | 6 | – | – | 1 | – | – | – | 1 | – | yes | go-sdk v2 |
| `cohesity_job_run` | 176 | 5 | – | – | 3 | – | – | – | – | – | yes | mgmt SDK |
| `cohesity_source_gcp` | 109 + 406 | 5 | – | – | – | – | 2 | – | 1 | – | yes | raw HTTP (private API) |
| `cohesity_gcp_external_target` | 94 + 134 | 5 | – | – | – | – | – | – | 1 | – | yes | SSH |

### 2.3 Coupling that must be broken first

| Location | Problem for the Framework |
|----------|---------------------------|
| `services/backup_policy_helper.go` (`BuildProtectionPolicy`, 846 LOC of expand/flatten on `map[string]interface{}`) | Takes `*schema.ResourceData`, but the Framework uses typed models (`types.List`, `types.Object`) |
| `services/notification_config_helper.go`, `smtpconfigure_helper.go`, `snmpconfigure_helper.go`, `syslog_server_helper.go` | Same pattern: `Build*Param(d *schema.ResourceData, …)` |
| `utils/utils.go` (`SuppressNodeIPsDiff`, `SuppressNetworkNameDiff`), `utils/validations.go` | Import `helper/schema` / `helper/validation` |
| Every resource | `configMetaData.(utils.Config)`, i.e. re-authenticates on every call |

**Decision:** introduce `internal/client` (go-sdk wrapper, context-aware, no Terraform imports) and keep *pure* mapping functions `apiModel ⇄ tfModel` per resource. With no mux, the SDKv2 packages are simply deleted at the end of the branch.

---

## 3. Target architecture

```
terraform-provider-cohesity/
├── main.go                         # providerserver.Serve (protocol 6)
├── internal/
│   ├── client/                     # go-sdk (7.5 branch) wrapper: auth/token cache, TLS, timeouts, retries, ctx
│   ├── provider/                   # Framework provider (Metadata/Schema/Configure/Resources/DataSources)
│   ├── resources/<name>/           # one package per resource, named like terraform-provider-instana (see below)
│   ├── fwtypes/                    # custom types: unordered IP list, GCP network name
│   ├── fwvalidators/               # email, NetApp source type, FQDN, shell-safe identifiers
│   └── acctest/                    # ProtoV6 factories, env-based config, pre-checks, state-compat helpers
├── templates/ docs/ examples/      # tfplugindocs
└── terraform-registry-manifest.json  # protocol_versions: ["6.0"]
```

Resource packages follow the naming of [terraform-provider-instana](https://github.com/instana/terraform-provider-instana/tree/main/internal/resources/automationaction). The package is the resource name without the provider prefix and underscores (`cohesity_configure_smtp` → `configuresmtp`). Its files are:

| File | Contents |
|------|----------|
| `resource-<name>.go` | Schema, CRUD, import and API mapping (`<name>` in kebab case, e.g. `configure-smtp`) |
| `resource-<name>-constants.go` | Resource name, field names, descriptions, error and warning texts |
| `<name>-model.go` | Terraform model structs |
| `resource-<name>_test.go` | Unit tests (same package) |
| `resource-<name>_acc_test.go` | Acceptance tests (`<package>_test`) |

The legacy `cohesity/` package (SDKv2) stays untouched on the branch until the integration milestone (M5), so it remains the reference implementation for behaviour comparisons. It is then deleted in one commit.

### 3.1 Release `go.mod` (direct requirements)

| Module | Version | Purpose |
|--------|---------|---------|
| `github.com/hashicorp/terraform-plugin-framework` | v1.19.0 | provider/resources |
| `github.com/hashicorp/terraform-plugin-framework-validators` | v0.19.0 | `stringvalidator`, `int64validator`, `listvalidator`, `resourcevalidator`, … |
| `github.com/hashicorp/terraform-plugin-framework-timeouts` | v0.7.0 | `timeouts {}` for NGCE create/expand and job runs |
| `github.com/hashicorp/terraform-plugin-framework-nettypes` | v0.3.0 | `iptypes.IPAddress` (the validators module has no IP validator) |
| `github.com/hashicorp/terraform-plugin-go` | v0.31.0 | protocol server |
| `github.com/hashicorp/terraform-plugin-log` | v0.11.0 | `tflog` with field masking |
| `github.com/hashicorp/terraform-plugin-testing` | v1.16.0 | acceptance + state-compat tests |
| `github.com/hashicorp/terraform-plugin-docs` | v0.25.0 | docs generation (tooling) |
| `github.com/cohesity/go-sdk` | `7.5` branch, pinned to commit `629d225` (`v0.0.0-20261217073045-629d22553bcb`) | the only Cohesity API client (Scenario B). Switch to the `v0.75.x` tag once published: the untagged pseudo-version sorts below v0.74.2, so `go get -u` would otherwise move back to the 7.4 SDK |
| ~~`terraform-plugin-sdk/v2`~~, ~~`terraform-plugin-mux`~~ | removed | not needed in a single-release migration |

### 3.2 Protocol version decision

| Option | Terraform CLI support | Notes | Decision |
|--------|-----------------------|-------|----------|
| **Protocol 6** (`providerserver.NewProtocol6WithError`) | **1.0+** | Allows nested *attributes* for future resources/data sources; Framework default | **Recommended for v3.0.0** (major release; Terraform 1.0 is from 2021) |
| Protocol 5 (`providerserver.NewProtocol5WithError`) | 0.12+ | Everything the current schema needs still works (blocks; `ListAttribute` of `ObjectType` for computed `node_ip_map`) | Use only if Terraform < 1.0 users must be supported. Same effort. |

Write-only attributes (Terraform ≥ 1.11) and actions (Terraform ≥ 1.14) depend on the practitioner's Terraform version, not the protocol. They are opt-in additions.

---

## 4. Concept mapping: SDKv2 → Framework (as used in this repo)

| SDKv2 construct (where used) | Framework equivalent | Notes |
|------------------------------|----------------------|-------|
| `plugin.Serve(&plugin.ServeOpts{ProviderFunc})` (`main.go`) | `providerserver.Serve(ctx, provider.New(version), providerserver.ServeOpts{Address: "registry.terraform.io/cohesity/cohesity", ProtocolVersion: 6})` | |
| `schema.Provider{Schema, ResourcesMap, ConfigureContextFunc}` | type implementing `provider.Provider` (+ `ProviderWithValidateConfig`) | |
| `meta interface{}` / `utils.Config` | `resp.ResourceData` in `Configure`; each resource implements `ResourceWithConfigure` | Handle `req.ProviderData == nil` (called before configure during validate) |
| `schema.Resource{CreateContext, ReadContext, UpdateContext, DeleteContext}` | `resource.Resource` (`Metadata`, `Schema`, `Create`, `Read`, `Update`, `Delete`) | Update is **mandatory**: resources whose every attribute is `RequiresReplace` still need an (empty) Update |
| `*schema.ResourceData` `Get/GetOk/Set` | Typed model struct with `tfsdk:"…"` tags; `req.Plan.Get`, `req.State.Get`, `req.Config.Get`, `resp.State.Set` | `GetOk` zero-value semantics disappear, so check `IsNull()`/`IsUnknown()` |
| `d.HasChange/GetChange/HasChangesExcept` | compare `plan.X.Equal(state.X)` | |
| `d.Partial(true/false)` (`job_vmware`, `source_vmware`) | none (not needed) | Partial state on error: set what succeeded, then return diagnostics |
| `d.SetId("")` in Read | `resp.State.RemoveResource(ctx)` | |
| implicit `id` | explicit `"id": schema.StringAttribute{Computed: true, PlanModifiers: UseStateForUnknown()}` | Same state key, so state stays compatible |
| `diag.Errorf`, `diag.FromErr` | `resp.Diagnostics.AddError(summary, detail)` / `AddAttributeError(path.Root("x"), …)` | |
| `schema.TypeString/TypeInt/TypeBool` | `StringAttribute/Int64Attribute/BoolAttribute` (`types.String/Int64/Bool`) | `TypeInt` → `Int64` has an identical state representation |
| `TypeList` of primitives (`node_ips`, `program_names`, `allowed_ips`, `alert_types`, `day_of_week` …) | `ListAttribute{ElementType: types.StringType/Int64Type}` | |
| `TypeSet` + `schema.HashString` (`include`, `exclude`) | `SetAttribute{ElementType: types.StringType}` | No hash function needed |
| `TypeList` + `Elem: &schema.Resource` (config blocks) | `ListNestedBlock` | Keeps `name { … }` HCL syntax and list-of-objects state shape |
| `MaxItems: 1` (35× in backup policy, 3× in SNMP) | `ListNestedBlock` + `listvalidator.SizeAtMost(1)` | **Do not** use `SingleNestedBlock`: it changes the state shape from list to object, which breaks state |
| `Required: true` on a block (`regular`, `retention`, `schedule`) | blocks cannot be `Required` → `listvalidator.IsRequired()` + `SizeAtLeast(1)` | |
| `Computed` block (`node_ip_map`) | blocks cannot be computed → `ListNestedAttribute{Computed: true}` (protocol 6) | Not user-configurable, so non-breaking; references `x.node_ip_map[0].node_id` unchanged |
| `Default: …` | `Default: stringdefault.StaticString(…)` / `int64default` / `booldefault` **and** `Computed: true` | |
| `Default` on a list *element* schema (`severities`, `categories`) | not supported (and ineffective in SDKv2 today) | Drop; do **not** introduce a list default (would change behaviour) |
| `DefaultFunc: EnvDefaultFunc` on a **resource** attribute (`source_vmware.password` ← `COHESITY_SOURCE_VMWARE_PASSWORD`) | not supported | Make `Optional`; resolve `config ?? env` inside Create/Update; `ValidateConfig` warns when both are empty |
| `ValidateFunc: validation.StringInSlice` | `stringvalidator.OneOf(…)` | |
| `validation.IntAtLeast/IntBetween` | `int64validator.AtLeast/Between` | |
| `validation.IsIPAddress` (7 uses) | `iptypes.IPAddressType` custom type (nettypes) **or** small custom `validator.String` | Custom type changes the Go type only, not state |
| `validation.StringIsNotEmpty` | `stringvalidator.LengthAtLeast(1)` | |
| Custom `ValidateFunc` (`IsValidEmail`, `IsValidNetappSourceType`, `ValidateCommaSeparatedIPList`, `ValidateOptionalIP`) | custom `validator.String` implementations in `fwvalidators` | |
| `DiffSuppressFunc: SuppressNodeIPsDiff` (order-insensitive list) | custom `ListType` implementing `ListValuableWithSemanticEquals` (order-insensitive) | Keeps `List` type, so no state migration |
| `DiffSuppressFunc: SuppressNetworkNameDiff` (`…/networks/<name>` suffix) | custom `StringType` with `StringValuableWithSemanticEquals` | |
| `ForceNew` (`job_run.name`) | `stringplanmodifier.RequiresReplace()` | |
| `Sensitive` | `Sensitive: true` (+ optional `WriteOnly: true` variants, TF ≥ 1.11) | |
| `Importer: ImportStatePassthroughContext` | `ResourceWithImportState` + `resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)` | |
| (none) cross-attribute rules done in CRUD (SMB creds when `backup_smb_volumes`, apps subnet when `add_apps`) | `ResourceWithConfigValidators` (`resourcevalidator.RequiredTogether`, custom) | Errors move from apply time to plan time (improvement) |
| ad-hoc `time.Sleep` polling, `operation_timeout` attribute | `timeouts.Block(ctx, timeouts.Opts{Create, Update})` + `ctx` cancellation | Keep `operation_timeout` for compatibility |
| `log.Printf` / `fmt.Printf` | `tflog.Info/Debug(ctx, msg, fields)` + `tflog.MaskFieldValuesWithFieldKeys(ctx, "password", …)` | |
| `helper/resource.Test` + `Providers` (deprecated) | `terraform-plugin-testing/helper/resource.Test` + `ProtoV6ProviderFactories` | |
| `testAccProvider.Meta()` in check functions | build a client from env vars in `acctest` | Framework providers expose no `Meta()` |
| `Provider().InternalValidate()` unit test | schema validation via `providerserver` / `GetProviderSchema` diagnostics test | |
| `provider_sensitive_test.go` (walks `schema.Schema`) | rewrite to walk Framework schema attributes/blocks | Keep the guard |

---

## 5. Delivery strategy for a single release

### 5.1 Approach

| Aspect | Plan |
|--------|------|
| Branch | `feature/plugin-framework-migration` (exists). Merge `main` into it weekly. `main` and `release/v2.1.x` accept **security/critical fixes only** until GA; every such fix is forward-ported to the branch in the same week. |
| Code layout during development | New code in `internal/…`, old code in `cohesity/` untouched. `main.go` on the branch points at the Framework provider from M0. Resources not yet migrated are simply absent from branch builds, which is acceptable because no public release is cut from the branch before GA. |
| Per-resource gate (every milestone) | schema + model + CRUD + mapping + unit tests + acceptance test + **state-compat test against the published v2.1.3** + regenerated docs. A resource counts as "done" only when its empty-plan state-compat test is green. |
| Integration gate (M5) | All 12 resources present; old `cohesity/` package and SDKv2 removed; full example matrix passes; upgrade rehearsal and rollback test pass. |
| Stabilisation (M6) | Feature freeze on the branch; bug fixes only; optional public pre-release `v3.0.0-rc.1…N` for early adopters (registry pre-releases are never picked by `~>` constraints). |
| GA (M7) | `v3.0.0` with upgrade guide, CHANGELOG, docs. |

### 5.2 Internal milestones (no public releases until GA)

| Milestone | Content | Exit criteria |
|-----------|---------|---------------|
| M0 — Foundation | Go 1.26 + dependency upgrade (Report 1); `internal/client` on go-sdk; Framework provider (schema, `Configure`, TLS options); `acctest` harness incl. state-compat helper; CI | Provider configures against a real cluster; CI green |
| M1 — Wave 1: config resources | `syslog_server`, `configure_smtp`, `configure_snmp`, `configure_notification_rules` | Per-resource gate green |
| M2 — Wave 2: sources and jobs | `source_vmware`, `source_netapp`, `source_gcp`, `job_vmware`, `job_run` | Per-resource gate green; `examples/vmware-workflow` end-to-end green; management-sdk-go no longer referenced by new code |
| M3 — Wave 3: backup policy | `backup_policy` (incl. importer, mapping-bug fixes) | Per-resource gate green; ≈ 40 round-trip unit tests |
| M4 — Wave 4: infrastructure resources | `gcp_external_target`, `ngce_cluster` (REST instead of SSH, or hardened SSH fallback) | Per-resource gate green on NGCE and GCP environments |
| M5 — Integration | Delete `cohesity/` (SDKv2) package, `vendor/` refresh/removal, all v3.0.0 breaking-change items (§7.1) finalised, docs, upgrade guide | Integration gate green (§8.4) |
| M6 — Stabilisation | Bug bash, optional RCs, performance/timeout checks, security re-scan (`govulncheck`, `gosec`) | Zero open P1/P2 defects; release checklist (§11) complete |
| M7 — GA | Tag `v3.0.0` | — |

### 5.3 Release gating checklist (Go / No-Go)

- [ ] All 12 resources migrated; `grep -r terraform-plugin-sdk` returns nothing.
- [ ] State-compat test (v2.1.3 → v3.0.0, empty plan) green for every resource and every example in `examples/resources/**`, apart from the documented one-time diffs from defect fixes (BC-12).
- [ ] Upgrade rehearsal on at least 3 real (copied) workspaces: `terraform init -upgrade`, then `plan` shows only the documented diffs.
- [ ] Rollback test: state written by v3.0.0 can be read by v2.1.3 (schema version unchanged at 0; new-only attributes such as `*_wo` versions must be tolerated, which SDKv2 does by stripping unknown attributes on state upgrade). Verified by test, not assumed.
- [ ] `go vet`, `golangci-lint`, `govulncheck` (0 findings), `go test -race` green.
- [ ] Upgrade guide reviewed by support/field engineering.

---

## 6. Per-resource migration detail

Effort figures are person-days for an engineer familiar with Go and Terraform. Each covers *schema + model + CRUD + mapping + unit tests + acceptance/state-compat tests + docs*. Scenario A is like-for-like; Scenario B adds API consolidation and the correctness/security fixes from Report 2. References to "BC-xx" point to §7.1.

### 6.1 `cohesity_syslog_server`: A 1.5 d · B 2 d

| Attribute | SDKv2 | Framework |
|-----------|-------|-----------|
| `id` | implicit | `StringAttribute{Computed, UseStateForUnknown}` |
| `name` | String, Required | `StringAttribute{Required}` |
| `ip_address` | String, Required, `IsIPAddress` | `StringAttribute{Required, CustomType: iptypes.IPAddressType{}}` |
| `port` | Int, Required, `IntBetween(1,65535)` | `Int64Attribute{Required, Validators: int64validator.Between(1,65535)}` |
| `protocol` | String, Required, `StringInSlice(tcp,udp)` | `stringvalidator.OneOf("tcp","udp")` |
| `is_enabled` | Bool, Optional, Default true | `BoolAttribute{Optional, Computed, Default: booldefault.StaticBool(true)}` |
| `ca_certificate` | String, Required | `StringAttribute{Optional}`; required at plan only when TLS is enabled |
| `program_names` | List(String), Required | `ListAttribute{ElementType: StringType, Required}` |

Behavioural items:
- Read currently sets `is_tls_enabled`, which is not in the schema. SDKv2 silently ignores this; the **Framework raises an error**.
- The GET call expects HTTP 202; replace it with go-sdk `GetSyslogServerByID`.
- Add `tls_enabled` (Optional+Computed, default `true`) as a non-breaking addition.

**Status: ported (M1).** `internal/resources/syslogserver`. Verified on Cohesity 7.5 (`7.5_release-20261005`):

| Finding on 7.5 | Handling in the port |
|----------------|----------------------|
| Create, update and the supported-program-names call answer **202**; go-sdk expects 201/200 and reports an error | `client.AcceptStatus(202, expected)` per call; get also mapped (older clusters answer 202) |
| Get answers **200**, but v2.1.4 requires 202, so **v2.1.4 fails every apply of this resource on 7.5** | n/a in the port; state-compat acceptance test skipped on 7.5 (no valid v2.1.4 state can exist there). Offline test feeds v2.1.4-shaped state through `UpgradeResourceState` instead |
| v2.1.4 always sends `isTlsEnabled: true`; 7.5 rejects TLS for udp, so **udp servers (including the shipped example) cannot be created** | `tls_enabled` defaults to `true` for tcp and `false` for udp (instead of a static `true`); udp + `tls_enabled = true` rejected at plan |
| A missing ID returns **500** "Failed to find syslog server", not 404 | Absence confirmed by listing; resource removed from state when gone |
| `caCertificate` is never returned | Kept from state; import ignores it. v2.1.4 wrote `""` on read (perpetual diff) |
| With tcp + TLS, the cluster requires `ca_certificate` to be a real CA (`CA:TRUE`) | Documented on the attribute |
| Without TLS the cluster accepts no CA certificate; with TLS and none it answers **500** "CA certificate is not specified" | `ca_certificate` made Optional (v2.1.4 required it, even for udp); TLS without it is rejected at plan with the fix in the message |
| With tcp and forwarding enabled, the cluster checks the server is reachable ("Host … is not reachable via port … with tcp", 500); udp, or `is_enabled = false`, is not checked | Documented on the resource |
| An update that omits `facilityList`, `msgPatternList`, `rawMsgPatternList` keeps the cluster's values | Not exposed (as in v2.1.4); values set in the UI survive Terraform updates |
| Valid program names are cluster-defined (`sshd`, `cluster_audit`, …); e.g. `kernel` is rejected | Left to the API error; no client-side list |

These are BC-12-type behaviour changes (things that failed now work); no state migration is needed.

### 6.2 `cohesity_configure_smtp`: A 1 d · B 1.5 d

Singleton cluster setting; keep the ID format `smtp-config-<unix time>`.
- `password` is Optional/Sensitive and not returned by the API, so keep the planned value in state.
- `use_ssl` default `false` becomes a `booldefault`.
- `port` gains `int64validator.Between(1,65535)` (BC-06).

**Status: ported (M1).** `internal/resources/configuresmtp`. Verified on Cohesity 7.5, including a v2.1.4 → Framework state-compat test with an empty plan:

| Finding on 7.5 | Handling in the port |
|----------------|----------------------|
| GET answers `null` when SMTP was never configured; go-sdk decodes it as an empty struct | Empty hostname means "not configured": removed from state |
| PUT replaces the whole configuration; omitted fields are cleared | Every attribute is sent on each apply; removing `username` clears it on the cluster (tested) |
| `password` is never returned | Kept from plan/state; import ignores it. v2.1.4 wrote `""` on read; read now treats `""` as unset |
| v2.1.4 sends `username: ""` when unset, and the cluster stores and returns `""` | An empty username from the cluster reads as null (the cause of a non-empty plan in the state-compat test before this fix) |
| Port 0 is rejected (400) | `Between(1,65535)` at plan |
| DELETE answers 204 and succeeds when nothing is configured | Used as is |
| `isActive` (pause email without removing the configuration) is reset to `true` by any PUT that omits it | New `is_active` (Optional+Computed, keeps the cluster's value when not set), so a pause made in the UI survives Terraform updates (tested) |

New constraints (BC-06): `port` 1–65535; `smtp_server`, `sender_email_address`, `username` and `password` must not be empty strings (an empty password would otherwise be an endless diff, as the cluster never returns it).

### 6.3 `cohesity_configure_snmp`: A 2 d · B 2.5 d

| Attribute | Framework |
|-----------|-----------|
| `agent_port`, `trap_port` (Default 161/162) | `Int64Attribute{Optional, Computed, Default}` + port validator |
| `server` | `StringAttribute{Required}` |
| `snmp_version` (Default `V2C`) | `Optional, Computed, Default "V2C"`, `OneOf("V2C","V3")` |
| `read_user`, `write_user`, `trap_user` (`MaxItems:1` blocks) | `ListNestedBlock` + `SizeAtMost(1)`; nested `auth_password`/`priv_password` `Sensitive` |

Consistency hazards the Framework will expose:
- **Secrets read back from the API.** Read writes `auth_password`/`priv_password` from the API and maps protocol names (`kAuthMD5` → `MD5`). If the API masks passwords, or the config uses different casing, the post-apply state won't match the plan and the Framework reports "inconsistent result". Take secrets from plan/state only, never from the API.
- **V2C overrides.** For V2C the code forces user names and protocols that differ from config. Make those nested attributes `Optional+Computed`, or stop overriding them.
- **Invalid example.** The shipped example uses `auth_protocol = "auth_protocol"`. With `OneOf("MD5","SHA")` it is rejected (BC-06); fix the example.

**Status: ported (M1).** `internal/resources/configuresnmp`. Verified on Cohesity 7.5, including a v2.1.4 → Framework state-compat test with an empty plan:

| Finding on 7.5 | Handling in the port |
|----------------|----------------------|
| There is no DELETE endpoint; only PUT with `operation: kOperationDisable`, after which GET still returns the disabled configuration | Destroy disables SNMP. A disabled (or never configured, `null`) configuration reads as gone |
| The cluster checks that `server` is reachable on **every** PUT, including disable | Documented; the delete error explains it. Acceptance tests use the cluster VIP (`COHESITY_SNMP_SERVER` overrides) |
| A read or write user is required; a trap user alone is rejected | Plan warning naming the fix (a warning, not an error, in case older clusters differ). A trap user is still always sent, as in v2.1.4, so omitting `trap_user` resets it to the default (documented) |
| `vip` and `systemInfo` in a PUT are ignored (not stored) | Not exposed; nothing is lost by omitting them |
| V3 rejects MD5 and DES ("deprecated and not supported"); SHA, SHA224–SHA512, AES, AES192, AES256 work. V2C still accepts the MD5/DES values v2.1.4 sends | Validators allow all go-sdk values (older clusters may accept MD5/DES); documented. The example uses SHA256/AES256 |
| Passwords are never returned; V2C users come back with only `userName` and `securityLevel` | Passwords and V2C protocols kept from plan/state; v2.1.4's `""` values read as null |
| V3 protocols are returned | Compared with what was actually sent, so drift is detected without diffs for values the provider does not send (for example `priv_protocol` without `auth_protocol`) |
| The cluster always returns a trap user | Only user blocks declared in configuration are tracked (import takes all). v2.1.4 stored the default trap user and so showed a permanent diff when `trap_user` was omitted |
| **v2.1.4 crashes** reading when SNMP was never configured (it dereferences the empty `version`) | n/a in the port |

Warnings at plan: no `read_user`/`write_user`; V2C user blocks with auth/priv settings (ignored for V2C); V3 `priv_protocol` without `auth_protocol` (not sent). Blocks that are still unknown at validation (dynamic blocks) are skipped rather than failing. New constraints (BC-06): protocol enums, ports 1–65535, non-empty `server`, `user_name` and passwords.

### 6.4 `cohesity_configure_notification_rules`: A 2.5 d · B 3 d

| Attribute | Framework |
|-----------|-----------|
| `rule_name` | Required String |
| `syslog_enabled`, `snmp_enabled` (Default false) | Bool + `booldefault.StaticBool(false)` |
| `email_delivery_targets` (block list) | `ListNestedBlock`: `email_address` (Required, email validator), `recipient_type` (Optional+Computed, Default `kTo`, `OneOf(kTo,kCc)`) |
| `webhook_delivery_targets` (block list) | `ListNestedBlock`: `webhook_url` (Required, **Sensitive**: new, non-breaking), `curl_options` (Optional, **Sensitive**) |
| `tenant_id` | Optional String |
| `alert_types` | `ListAttribute{ElementType: Int64Type}` |
| `severities`, `categories` | `ListAttribute{ElementType: StringType}` + `listvalidator.ValueStringsAre(stringvalidator.OneOf(…))`. **No default**: the SDKv2 element default never applied. |

Bugs that must be fixed as part of the port, because the Framework won't accept them:
- `alert_names` vs `alert_types` mismatch.
- Read sets struct slices.
- Update does not refresh state.

### 6.5 `cohesity_source_vmware`: A 2.5 d · B 3 d

- **Defaults:** 8 defaults → `*default.Static*` with `Computed`.
- **Password:** `Required` + `EnvDefaultFunc` → `Optional` + env resolution in Create/Update (§4).
- **`vmware_type`:** add `OneOf("VCenter","VCloudDirector","HostSystem")` and `RequiresReplace()`. Today a change is silently ignored because the code checks `vmwareType` (BC-12).
- **Read:** must actually refresh attributes (endpoint, username, throttling settings).

**Framework consistency hazard:** when the related toggle is off, Update overwrites `number_of_streams`, `new_task_latency`, `active_task_latency` and `ca_certificate` with defaults (`resource_cohesity_source_vmware.go:263, 277, 289-290`). If the user's config holds other values, the Framework raises "inconsistent result after apply".
- Recommended fix (non-breaking): keep the configured values in state and only omit them from the API request.
- Alternative: add `ConfigValidators` that reject the combination. Not recommended, because it breaks existing configs.

API: management-sdk-go → go-sdk v1 `protection_sources.*` (same models).

### 6.6 `cohesity_source_netapp`: A 2 d · B 2.5 d

- **Schema:** `endpoint` → `iptypes.IPAddressType`; `source_type` → `OneOf("kCluster","kVserver")`; `backup_smb_volumes` default false; `allowed_ips`/`disallowed_ips` → `ListAttribute(String)` with IP element validation.
- **Cross-attribute rule:** `smb_username` + `smb_password` required when `backup_smb_volumes` → `ConfigValidators`.
- **Null vs empty:** when the API returns `[]` for IP filters and the config omits them, state must be **null**, not `[]`, otherwise there's a perpetual diff.
- **Bugs to fix:** the nil-pointer panic in `WithSMBCredentials`; password fields missing from change detection (BC-12).

### 6.7 `cohesity_source_gcp`: A 1.5 d · B 2.5 d

- `vpc_network`/`vpc_subnetwork` use `DiffSuppressFunc` because the server returns `projects/…/networks/<name>`. Replace with a custom `GcpNetworkNameType` with semantic equality.
- `client_private_key` stays Sensitive, plus an optional write-only variant (NB-19).
- Scenario B replaces the private `/backupsources` raw calls with go-sdk v1 `backup_sources.*` and removes the request-body-in-error leak.

### 6.8 `cohesity_job_vmware`: A 3 d · B 4 d

| Attribute | Framework |
|-----------|-----------|
| `name`, `protection_source`, `policy`, `storage_domain` | Required String; `protection_source` gets `RequiresReplace()` (today Update returns an error instead) |
| `timezone` (Default `America/Los_Angeles`) | String + default (+ optional IANA tz validator) |
| `include`, `exclude` (`TypeSet`) | `SetAttribute{ElementType: StringType}` |
| `qos_type` (Default `BackupHDD`), `priority` (Default `Medium`) | defaults + `OneOf` (BC-06) |
| `full_sla` (120), `incremental_sla` (60) | `Int64Attribute` + defaults |
| `delete_snapshots` (false) | Bool default; used only in Delete, so read it from **state** in Delete (`req.State`) |

- **API:** keep the v1 protection-job API so numeric IDs stay state/import compatible (BC-11 excluded).
- **Cleanup:** replace the `golang-collections` queue.
- **Read:** must populate attributes (today it only checks existence).

### 6.9 `cohesity_job_run`: A 1.5 d · B 2.5 d

An *imperative* operation modelled as a resource: a `timestamp` change triggers a run, and Read/Delete are no-ops. Port it 1:1:
- `name` `RequiresReplace`; `timestamp` Required.
- `run_type`: Default `Regular`, `OneOf(Regular,Full,Log,System)`.
- `state`: Default `start`, `OneOf(start,stop)`.
- `operation_timeout`: Default 120.
- Fix the "timeout = success" defect so it returns an error (BC-12), and respect `ctx`.

Optional in the same release (non-breaking, +1.5 d): a Framework **Action** `cohesity_protection_job_run` for Terraform ≥ 1.14 `action` blocks, with the resource marked deprecated (BC-13). Removal happens in a later major.

### 6.10 `cohesity_backup_policy`: A 7 d · B 10 d

The largest item: 67 attributes, 20 nested object types, and 35 `MaxItems:1` blocks (10 of them required). Nesting goes up to 6 levels (`backup_policy › regular › full_backups › schedule › month_schedule › day_of_week`).

| Element | Framework translation |
|---------|-----------------------|
| Top-level scalars (`name`, `description`, `data_lock` `OneOf`, `version` Default 1, `is_cbs_enabled`, `last_modification_time_usecs`, `skip_interval_mins`, `enable_smart_local_retention_adjustment`) | `String/Int64/Bool` attributes. `last_modification_time_usecs` is server-managed, so make it `Optional+Computed` with `UseStateForUnknown` (today it's Optional only, and the Framework will flag an inconsistency when the server bumps it) |
| `backup_policy`, `retry_options` (MaxItems 1) | `ListNestedBlock` + `SizeAtMost(1)` |
| `regular`, `retention`, `schedule` (Required MaxItems 1) | `ListNestedBlock` + `IsRequired()` + `SizeBetween(1,1)` |
| `incremental`, `full`, `full_backups`, `log`, `bmr`, `cdp`, `storage_array_snapshot`, `*_schedule`, `data_lock_config` | `ListNestedBlock` + `SizeAtMost(1)` |
| `run_timeouts` (unbounded list) | `ListNestedBlock`; `backup_type` `OneOf(kRegular,kFull,kLog,kSystem,kHydrateCDP,kStorageArraySnapshot)` |
| `unit` fields | `OneOf(...)` per schedule type (as today) |
| `frequency`, `duration` | `int64validator.AtLeast(1)` |
| `day_of_week` lists | `ListAttribute(String)` + `ValueStringsAre(OneOf(Sunday…Saturday))` |
| `retry_options.retries` (3), `retry_interval_mins` (5) | defaults inside a nested block (nested attributes can be `Optional+Computed` with `Default`) |

Implementation notes:
- **Plan boundary:** model nested blocks as `types.List` of `types.Object` (not `[]struct`), so unknown values coming from other resources don't fail decoding.
- **Helper:** write a generic helper for "list-of-one block ⇄ pointer".
- **Mapping bugs:** fix the four bugs in Report 2 §5 (DEF-04, BC-12). Otherwise the Framework reports inconsistent results on every apply.
- **Importer:** add one (additive).
- **Tests:** about 40 table-driven expand/flatten round-trip unit tests.

### 6.11 `cohesity_gcp_external_target`: A 1.5 d · B 4 d

- **Immutability:** all five attributes are effectively immutable, so each gets `RequiresReplace()`. Today changes are silently ignored; now a change plans a replacement (BC-10).
- **Key file:** `client_private_key_file_path` stays (the file is read locally).
- **Scenario B:** go-sdk v2 `external_target.Create/Get/Delete` replaces SSH.
- **Delete:** must stay **opt-in** via `delete_on_destroy` (default `false`). Existing users expect archive targets to survive `terraform destroy`.

### 6.12 `cohesity_ngce_cluster`: A 5 d · B 10 d

| Attribute | Framework |
|-----------|-----------|
| `name`, `hostname` (immutable today via error), `subnet_gateway`, `subnet_mask`, `ntp_servers`, `domain_names` | String. For `hostname`, `RequiresReplace()` would plan a **cluster destroy**, so keep "cannot change" as a plan-time error via `ModifyPlan` (non-breaking) |
| `node_ips` (List(String) + order-insensitive `DiffSuppressFunc`) | `ListAttribute` with custom order-insensitive type; element IP validation |
| `dns_server_ips` (comma-separated string) | keep String + custom validator (BC-04 excluded) |
| `metadata_fault_tolerance`, `add_apps`, `apps_subnet*` | Int64 / Bool / String; cross-field rule → `ConfigValidators` |
| `node_ip_map` (Computed block list) | `ListNestedAttribute{Computed}` (protocol 6) + `UseStateForUnknown` |
| (new) `admin_password` | Sensitive (+ write-only variant). **Required only when creating a new cluster** (`ModifyPlan` check when prior state is null); the provider rotates the factory `admin` password at the end of Create (BC-07) |
| (new) `timeouts` | `timeouts.Block(ctx, Opts{Create: true, Update: true})`, defaults 4 h / 2 h |

Hazards:
- Read calls SSH and sleeps 30 s on every refresh.
- There are `log.Fatalf` paths that crash the provider.
- Read derives `node_ips` from the cluster and may reorder them; the semantic-equality type handles this.

Scenario B replaces SSH/`iris_cli` with REST (`clusters.CreateCloudCluster`, `ExpandCloudCluster`, `MarkNodeForRemoval`, `nodes.RemoveNode`, `GetClusterStatus`). This must be validated on NGCE images; it is the largest uncertainty in the plan (+3 d contingency). If REST is not viable by M4, ship the hardened SSH path (Report 2 C-02 interim fixes) in v3.0.0.

---

## 7. Breaking and non-breaking changes in v3.0.0

Legend for **Impact**: *HCL* = practitioner configuration must change; *State* = state format/IDs change; *CLI* = minimum Terraform version; *Behaviour* = same config, different outcome.
Legend for **Decision in the single release**: **Included** = ships in v3.0.0; **Softened** = ships in a form that only affects new or invalid configs; **Deferred** = deprecated now, removed in a later major; **Excluded** = not done.

### 7.1 Breaking changes

| ID | Change | Affected | Impact | Decision | How it is delivered in v3.0.0 |
|----|--------|----------|--------|----------|-------------------------------|
| BC-01 | Plugin protocol 5 → 6 | all users | CLI (Terraform ≥ 1.0) | **Included** | Manifest `protocol_versions: ["6.0"]`; upgrade guide states minimum Terraform 1.0. *Alternative:* stay on protocol 5 (same effort) if Terraform < 1.0 must be supported. |
| BC-02 | Converting `MaxItems:1`/list blocks to nested attributes (`x = { … }`) or `SingleNestedBlock` | backup_policy, snmp, notification rules | HCL + State | **Excluded** | Keep `ListNestedBlock`, so existing HCL and state work unchanged |
| BC-03 | `node_ips` List → Set | ngce_cluster | State + HCL (`node_ips[0]` references break) | **Excluded** | Order-insensitive custom list type instead |
| BC-04 | `dns_server_ips`/`ntp_servers`/`domain_names` comma-strings → lists | ngce_cluster | HCL + State | **Excluded** | Keep strings; list variants can be added later as non-breaking additions |
| BC-05 | TLS certificate verification **on by default** | users whose cluster has a self-signed/untrusted certificate — **likely most users** (see §7.4) | Behaviour (apply fails until a CA is supplied or verification is explicitly disabled) | **Open decision (§7.4)** | New provider attributes `ca_certificate` (PEM), `tls_server_name` and `insecure_skip_verify`, with environment fallbacks, exist (implemented in `internal/client`). What happens when neither `ca_certificate` nor `insecure_skip_verify` is set is undecided. |
| BC-06 | Validators on previously free-form values (`qos_type`, `priority`, `run_type`, `state`, `vmware_type`, `snmp_version`, `auth_protocol`, `priv_protocol`, port ranges) | configs with invalid values (e.g. the shipped SNMP example `auth_protocol = "auth_protocol"`) | HCL (validation error at plan) | **Included** | Errors with the allowed-value list in the message; examples fixed; upgrade guide lists every new constraint. *Softer alternative:* emit warnings in v3.0.0 and errors in v4. |
| BC-07 | `cohesity_ngce_cluster` admin password must be supplied and the factory password is rotated | users **creating new** NGCE clusters | HCL (new clusters only) | **Softened** | `admin_password` is enforced only when the resource is being created; existing clusters in state are unaffected |
| BC-08 | Secrets become write-only (no longer stored in state) | users reading secrets from state; Terraform < 1.11 | CLI + State | **Deferred** | v3.0.0 adds `password_wo`/`*_wo` + `*_wo_version` alongside existing attributes (`ConflictsWith`), plus a `PreferWriteOnlyAttribute` warning. Originals are deprecated; removal in v4. |
| BC-09 | `support_password` removed (SSH eliminated) | NGCE / GCP external target users | HCL (unknown attribute) | **Deferred** | Accepted but ignored, with a `DeprecationMessage`; removed in v4. If SSH is kept (M4 fallback), it stays functional. |
| BC-10 | `cohesity_gcp_external_target` attribute changes now plan a replacement | GCP archive users | Behaviour | **Included** | `RequiresReplace` on all attributes (documented). Real deletion only with `delete_on_destroy = true` (default `false`, which keeps today's "destroy leaves the target" behaviour). |
| BC-11 | `cohesity_job_vmware` moved to the v2 protection-group API | job users | State (ID format) | **Excluded** | Keep v1 API and numeric IDs |
| BC-12 | Defect fixes that change outcomes: `job_run` timeout now fails; `alert_types` now sent; `vmware_type` change now replaces; NetApp password rotation now applied; backup-policy `full_backups` now sent; Read now refreshes drifted attributes | affected resources | Behaviour (first plan after upgrade may show diffs) | **Included** (unavoidable: the Framework rejects the buggy code paths) | "BUG FIXES / BEHAVIOUR CHANGES" section in CHANGELOG and upgrade guide, each with the expected one-time plan diff |
| BC-13 | `cohesity_job_run` superseded by an Action | job_run users | HCL (only at future removal) | **Deferred** | Resource deprecated (optional action added in v3.0.0); removal in a later major |
| BC-14 | Error message texts change | scripts that grep error output | Behaviour | **Included** (unavoidable) | Documented |

**Net effect for a typical user upgrading v2.1.3 → v3.0.0:**
1. Terraform ≥ 1.0.
2. Depending on the BC-05 decision (§7.4): possibly supply `ca_certificate` or set `insecure_skip_verify = true`.
3. Fix any invalid enum/port values.
4. Review the one-time plan diffs caused by defect fixes.

No HCL restructuring and no state surgery are needed.

### 7.2 Non-breaking changes (state and HCL compatible when implemented as described)

| ID | Change | Why it is safe |
|----|--------|----------------|
| NB-01 | SDKv2 → Framework implementation of all 12 resources with identical names, attribute names, types and block structure | Same schema means the same state JSON; verified by state-compat tests (§8.3) |
| NB-02 | Provider `cluster_vip/username/password` `Required+EnvDefaultFunc` → `Optional` + env fallback in `Configure` | Every previously valid config (explicit or env) still works |
| NB-03 | `cluster_domain` default moves into `Configure` | Same effective value |
| NB-04 | `source_vmware.password` env default emulated in CRUD | Same effective value |
| NB-05 | Explicit `id` attribute | Same state key |
| NB-06 | `TypeInt` → `Int64`, `TypeSet` → `SetAttribute`, `TypeList` → `ListAttribute`/`ListNestedBlock` | Identical wire/state types |
| NB-07 | `Default`s re-implemented with `*default` + `Computed` | Same planned value; the plan shows the value instead of computing it later (cosmetic) |
| NB-08 | Computed `node_ip_map` block → computed nested attribute | Never configurable; reference paths unchanged |
| NB-09 | `DiffSuppressFunc` → semantic-equality custom types | Same "no diff" outcome |
| NB-10 | Cross-attribute checks moved from apply to plan (`ConfigValidators`) | Same rule, earlier feedback; only configs that already failed at apply are affected |
| NB-11 | `timeouts {}` block added (`ngce_cluster`, `job_run`, `source_*`) | Optional, additive |
| NB-12 | Importer added to `cohesity_backup_policy` | Additive |
| NB-13 | `webhook_url`/`curl_options` marked `Sensitive` | Output masking only |
| NB-14 | `UseStateForUnknown` on `id` and stable computed attributes | Less "(known after apply)" noise |
| NB-15 | `tflog` structured logging with secret masking | Log format only |
| NB-16 | Single shared go-sdk client with token cache, timeouts, retries, `ctx` cancellation | Internal; Ctrl-C now works |
| NB-17 | `syslog_server.tls_enabled`, `gcp_external_target.delete_on_destroy` added with defaults that preserve current behaviour | Additive |
| NB-18 | Optional `cohesity_protection_job_run` action | Additive (Terraform ≥ 1.14 to use) |
| NB-19 | New `*_wo` write-only secret attributes alongside existing ones | Additive, opt-in (Terraform ≥ 1.11) |
| NB-20 | New data sources (e.g. `cohesity_protection_policy`, `cohesity_storage_domain`, `cohesity_protection_source`), if added within scope | Additive |
| NB-21 | `tfplugindocs` regeneration with `MarkdownDescription` | Docs only |
| NB-22 | Go module path `github.com/terraform-providers/…` → `github.com/cohesity/terraform-provider-cohesity` | Internal; registry address unchanged |
| NB-23 | Contributor toolchain Go ≥ 1.25 (1.26/1.27 recommended) | Build-time only |

### 7.3 Framework semantics that cause *hidden* breakage if ignored

| Semantics | SDKv2 behaviour today | Framework behaviour | Where it bites in this repo | Required handling |
|-----------|----------------------|---------------------|-----------------------------|-------------------|
| Null vs zero value | `""`, `0`, `false`, `[]` treated as "unset" | Distinct; an Optional non-computed attribute must round-trip exactly | `description`, `tenant_id`, `apps_subnet*`, `allowed_ips`, `smb_username`, `ca_certificate` | Map API zero values back to null when the config was null (helper `stringOrNull`), or make the attribute `Optional+Computed` |
| Plan/apply consistency | Legacy type system: inconsistencies only logged as warnings | Hard error "Provider produced inconsistent result after apply" | `source_vmware` resets, SNMP read-back/overrides, backup-policy flatten bugs, `last_modification_time_usecs` | Return exactly the planned value for every configured attribute |
| Unknown values during plan | Usually decoded as zero | `IsUnknown()` must be handled; decoding into Go primitives fails | Any attribute fed from another resource (e.g. `protection_source = cohesity_source_vmware.x.endpoint`) | Use `types.*` in models; guard `ModifyPlan`/validators against unknown |
| `d.Set` errors | Ignored (90 call sites, many failing silently) | `resp.State.Set` returns diagnostics; a schema/model mismatch is a runtime error | `alert_names`, `is_tls_enabled`, struct slices, `*string` in maps | Fix during the port (BC-12) |
| Defaults require `Computed` | `Default` on Optional | `Default` only valid on `Optional+Computed` | 31 defaults | Add `Computed: true` everywhere |
| Blocks cannot be Required/Computed | Allowed | Not allowed | 10 required blocks in backup policy, `node_ip_map` | List validators / attribute conversion (§4) |

Tip for finding these early: run the existing v2.1.3 acceptance tests with `TF_LOG=WARN` and collect every "legacy plugin SDK" consistency warning before porting each resource. Each warning becomes a Framework error.

### 7.4 Open decision: TLS verification default (BC-05)

**Finding (2026-12-16, during M0).** Go (since 1.15) verifies the server name only against the certificate's Subject Alternative Names (SANs); the Common Name is ignored. The test cluster (`7.5_release-20261005`) presents a self-signed certificate `O=Cohesity Inc, CN=Cohesity Inc Server` whose only SAN is `DNS:*.eng.cohesity.com`, with no IP SANs. A public scan of another 7.x cluster reported the same subject with **no SAN extension at all** (not verified by us). Connecting by IP, as most configurations do, therefore fails:

```
x509: cannot validate certificate for <cluster IP> because it doesn't contain any IP SANs
```

This happens **even when the certificate is supplied as `ca_certificate`**, because the chain-of-trust check passes but the server-name check does not. If the certificate has a DNS SAN, `tls_server_name` (or connecting by that name) fixes it; a certificate with no SANs cannot be verified at all. So with verification on by default, every cluster reached by an address its certificate does not list fails on the first `plan` after upgrading until the user sets `ca_certificate` and, when connecting by IP, `tls_server_name`. The v2.1.3 provider never noticed because it hard-codes `InsecureSkipVerify: true`.

**Options for clusters that set neither `ca_certificate` nor `insecure_skip_verify`:**

| Option | v3.0.0 behaviour | Upgrade impact | Security |
|--------|------------------|----------------|----------|
| A. Enforce (as originally planned) | Fail until `ca_certificate` (with a SAN-bearing cluster certificate) or `insecure_skip_verify = true` is set | Breaks most existing users on day one | Best |
| B. Warn, enforce in v4 | Connect without verification, emit a warning diagnostic on every run explaining how to enable verification | None | Same as today until v4 |
| C. Enforce, but default `insecure_skip_verify` from an env var | As A, but `COHESITY_INSECURE_SKIP_VERIFY=true` restores old behaviour without HCL changes | Breaks until the env var is set | Best for those who act |

**Deferred enhancement — trust a supplied cluster certificate without SANs.** When `ca_certificate` is set and the cluster presents exactly that certificate (or one signed by it), verify the chain but skip the SAN name check (a `VerifyConnection` callback). This makes `ca_certificate` usable with factory certificates while still rejecting any other certificate. Not implemented yet; revisit together with this decision.

**Needed to decide:** confirm with the platform team whether any current release ships a SAN-bearing default certificate, and get product/field input on A vs B vs C.

**Implemented for the secure path (2026-12-16, M0):**

| Item | Behaviour |
|------|-----------|
| `tls_server_name` | Verify the certificate against a name other than `cluster_vip` (for example the FQDN while connecting by IP) |
| Environment fallbacks | `COHESITY_CA_CERT_FILE` (path), `COHESITY_TLS_SERVER_NAME`, `COHESITY_INSECURE_SKIP_VERIFY`; HCL takes precedence |
| `ca_certificate` | Validated at `terraform validate` (PEM certificates only; a pasted private key is rejected without echoing it). When set, it **replaces** the system trust store rather than adding to it |
| Actionable TLS errors | No SANs, wrong name (lists the SANs and suggests `tls_server_name`), untrusted issuer (names it), expired. Handles the macOS verifier, which reports untrusted chains with a generic error |
| No retries on permanent failures | Certificate errors and 4xx login rejections are no longer retried. Previously a wrong password caused three logins per GET, risking account lockout |
| Warnings | Verification disabled; `ca_certificate` / `tls_server_name` ignored while `insecure_skip_verify` is true |

**Verified on the test cluster.** With `ca_certificate` set to the cluster's self-signed certificate and `tls_server_name = "cohesity.eng.cohesity.com"` (the FQDN on the VIP settings page), the full acceptance suite passes with verification on while connecting by IP; a wrong server name or CA is rejected. The CA-issued case was then verified too: a server certificate (SANs: FQDN and VIP) issued by a test CA was installed with `PUT /public/certificates/webServer` and loaded by restarting `kIris` through `POST /public/clusters/services/states` (about 20 s of UI/API downtime; importing a PFX in the certificate store alone does not change the web server certificate). With `ca_certificate` set to that CA and no `tls_server_name`, the full suite passes by IP; the previous certificate, a wrong server name and the system trust store are all rejected with the expected messages. Ask the platform team which releases or configurations put SANs on the self-signed certificate (for example, whether the `*.eng.cohesity.com` SAN comes from the configured FQDN). Acceptance tests now run with verification on.

---

## 8. Testing strategy

### 8.1 Unit tests (new: none exist today for services/utils)

| Area | Cases |
|------|-------|
| Mapping functions (per resource) | table-driven API ⇄ model round-trip, null/empty handling (≈ 40 for backup policy, 5–10 elsewhere) |
| Custom types | order-insensitive list equality, GCP network-name equality |
| Validators | email, NetApp type, IP, shell-safe identifiers |
| Client | token caching/refresh on 401, TLS config, timeouts (httptest server) |
| Provider | schema validation, env fallback in `Configure`, sensitive-attribute guard |
| Race | `go test -race ./...` in CI |

### 8.2 Acceptance tests (`terraform-plugin-testing` v1.16.0)

- **Harness:** `ProtoV6ProviderFactories` built from the Framework provider; `ConfigStateChecks`/`statecheck.ExpectKnownValue`.
- **Import:** `ImportState` + `ImportStateVerify` for all importable resources.
- **Destroy checks:** `CheckDestroy` uses an env-configured client (not `Meta()`).
- **Coverage:** every resource. Today only `source_vmware`, `job_vmware` and `job_run` have acceptance tests.

### 8.3 State-compatibility tests (the release safety net)

For every resource and every example config:

```go
resource.Test(t, resource.TestCase{
    Steps: []resource.TestStep{
        {   // 1. create with the last SDKv2 release from the registry
            ExternalProviders: map[string]resource.ExternalProvider{
                "cohesity": {Source: "cohesity/cohesity", VersionConstraint: "2.1.4"},
            },
            Config: cfg,
        },
        {   // 2. same config with the Framework build: must be a no-op
            ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
            Config:                   cfg,
            ConfigPlanChecks: resource.ConfigPlanChecks{
                PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
            },
        },
    },
})
```

Configs with an intentional BC-12 behaviour change use `plancheck.ExpectResourceAction` + `ExpectKnownValue` to assert the *documented* diff instead of an empty plan.

### 8.4 Integration gate (M5) and release rehearsal (M6)

| Test | Purpose |
|------|---------|
| Full example matrix (`examples/resources/**`, `examples/vmware-workflow`) on v3.0.0 | End-to-end create/update/import/destroy |
| Upgrade rehearsal: copy 3+ real workspaces (state + config), `init -upgrade` to the RC, `plan` | Detect undocumented diffs on real-world state |
| Rollback test: apply with v3.0.0, then plan with v2.1.3 | Confirms the downgrade path in the upgrade guide |
| Long-running operations: NGCE create/expand/shrink with `timeouts`, job run with cancel | Timeout and cancellation behaviour |
| Security re-scan: `govulncheck`, `gosec`, `osv-scanner` (offline) | Release must have 0 reachable vulnerabilities |

### 8.5 Environment needs

You need a Cohesity cluster (7.2.x), vCenter, NetApp ONTAP, a GCP project with a bucket, and NGCE node images (≥ 3 nodes for expand/shrink tests). In a single release, **GA is blocked** until the NGCE and GCP environments exist. They're on the critical path from week 1.

---

## 9. Effort estimate (single release)

### 9.1 Work breakdown (person-days)

| # | Work item | Scenario A (port only) | Scenario B (recommended) |
|---|-----------|----------------------:|-------------------------:|
| F1 | Go 1.26 + dependency upgrade, vet fixes (32 printf issues) | 1 | 1 |
| F2 | Framework provider skeleton, `Configure` with env fallback and TLS options, `main.go`, manifest (no mux) | 2 | 2 |
| F3 | `internal/client` on go-sdk (auth cache, TLS, timeouts, retries, ctx); remove management-sdk-go & raw HTTP | 2 (thin adapter over existing helpers) | 7 |
| F4 | Test harness (`terraform-plugin-testing`, factories, env config, state-compat helper) | 3 | 3 |
| F5 | Custom types and validators (`fwtypes`, `fwvalidators`), `tflog` masking | 2 | 2 |
| F6 | CI pipeline (build, vet, lint, `govulncheck`, unit, `-race`, acceptance on demand) | 1.5 | 1.5 |
| R1 | `syslog_server` | 1.5 | 2 |
| R2 | `configure_smtp` | 1 | 1.5 |
| R3 | `configure_snmp` | 2 | 2.5 |
| R4 | `configure_notification_rules` | 2.5 | 3 |
| R5 | `source_vmware` | 2.5 | 3 |
| R6 | `source_netapp` | 2 | 2.5 |
| R7 | `source_gcp` | 1.5 | 2.5 |
| R8 | `job_vmware` | 3 | 4 |
| R9 | `job_run` | 1.5 | 2.5 |
| R10 | `backup_policy` | 7 | 10 |
| R11 | `gcp_external_target` | 1.5 | 4 |
| R12 | `ngce_cluster` | 5 | 10 |
| X1 | Docs (`tfplugindocs` templates), **single comprehensive upgrade guide**, CHANGELOG | 2.5 | 3.5 |
| X2 | Acceptance environment setup & stabilisation | 3 | 4 |
| X3 | Integration gate: full example matrix, upgrade rehearsal, rollback test | 4 | 5 |
| X4 | v3.0.0 breaking-change items (TLS default, validators as errors, NGCE admin password, write-only variants, deprecations) | – | 3 |
| X5 | Code review, single release engineering (RCs + GA) | 1.5 | 2 |
| X6 | Stabilisation window (bug fixing after integration/RC feedback) | 3 | 4 |
| X7 | v2.1.x maintenance during the freeze (security backports/forward-ports, weekly `main` merges) | 1.5 | 2 |
| | **Subtotal** | **≈ 58** | **≈ 88** |
| | Contingency (15 % A / 25 % B: integration risk concentrated at the end) | ≈ 9 | ≈ 22 |
| | **Total (likely)** | **≈ 67** | **≈ 110** |
| | Range (optimistic to pessimistic) | 55 – 85 | 90 – 135 |

Compared with a phased plan, the single release saves the mux scaffolding and the five intermediate releases. It costs a larger integration and rehearsal effort, a dedicated stabilisation window, maintenance of the frozen v2.1.x line, and higher contingency. The net is roughly +20 person-days in Scenario B.

### 9.2 Calendar view (Scenario B, 2 engineers, one GA)

| Weeks | Engineer 1 | Engineer 2 | Milestone (internal) |
|-------|-----------|-----------|----------------------|
| 1–2 | F1, F2, F4, F6 | F3 (client), F5, X2 (environments) | M0 |
| 3–4 | R1, R2, R3 | R4, R5 | M1 (+ R5 starts M2) |
| 5–6 | R6, R7, R9 | R8, vmware-workflow end-to-end | M2 |
| 7–9 | R10 (backup policy) | R12 (NGCE, incl. REST validation), R11 | M3, M4 |
| 10 | X3 integration gate, delete SDKv2 package | X4 breaking-change items, X1 docs/upgrade guide | M5 |
| 11–12 | X6 stabilisation, RC(s), security re-scan | X6 stabilisation, upgrade rehearsal, rollback test | M6 |
| 13 | GA readiness review, tag **v3.0.0** | buffer | **M7: v3.0.0** |

X7 (v2.1.x maintenance) runs throughout at about half a day per fortnight. With 3 engineers, waves M2–M4 run in parallel and GA lands around week 10. Scenario A with 2 engineers lands around week 8.

---

## 10. Risks and mitigations

| Risk | Likelihood | Impact | Mitigation |
|------|-----------|--------|-----------|
| All regressions arrive in one release | High | High | Per-resource state-compat gate from M1; integration gate; upgrade rehearsal on real workspaces; optional RCs; tested rollback to v2.1.3 |
| Hidden plan/apply inconsistencies only show up against a real cluster | High | Medium | `TF_LOG=WARN` sweep of v2.1.3 runs before porting; state-compat tests for every example |
| Long-lived branch diverges from `main`; urgent fixes needed on v2.1.x | Medium | Medium | Feature freeze on SDKv2 code; security-only `release/v2.1.x`; weekly `main` merge into the branch; X7 budgeted |
| No NGCE / GCP test environment | Medium | **High (blocks GA)** | Secure environments in week 1; escalate early. Fallback: GA with those two resources ported like-for-like (Scenario A treatment) if REST validation cannot complete. |
| REST cluster-create not available on NGCE free nodes | Medium | Medium | Ship the hardened SSH path (Report 2 C-02 interim fixes) in v3.0.0; schedule REST for v3.1 (non-breaking internal change) |
| Backup-policy model complexity / regressions | Medium | High | Table-driven round-trip unit tests before the CRUD port; a single declarative schema description reused by schema, model and mapping |
| Users still on Terraform < 1.0 | Low | Medium | Protocol 5 alternative (same effort); decide before M0 |
| Users relying on silently-ignored invalid values | Medium | Low | Allowed-value lists in error messages and upgrade guide; softer warning-only alternative available |
| Users with self-signed cluster certificates hit TLS errors after upgrade (self-signed certificates list no IP SANs and may have no SANs at all, see §7.4) | High | **High** if BC-05 is enforced | Clear error text pointing at `ca_certificate` / `insecure_skip_verify`; first item in the upgrade guide |
| go-sdk behaviour differs from management-sdk-go for v1 calls | Low | Medium | Same REST endpoints; compare request payloads in unit tests with recorded fixtures |
| Effort overrun pushes the single GA date | Medium | Medium | 25 % contingency; scope lever: defer the optional items (action, data sources, write-only variants) without affecting compatibility |

---

## 11. Definition of done (v3.0.0 GA)

- [ ] No import of `github.com/hashicorp/terraform-plugin-sdk/v2` or `terraform-plugin-mux` remains; the legacy `cohesity/` package is deleted.
- [ ] Every resource has: Framework schema with descriptions, model, CRUD, importer (where applicable), unit tests, acceptance test, state-compat test from v2.1.3, regenerated docs.
- [ ] `go vet`, `golangci-lint`, `govulncheck` (0), `go test -race` green in CI.
- [ ] `terraform plan` against state created by v2.1.3 shows no changes for all examples, except the documented BC-12 fixes.
- [ ] Upgrade rehearsal and rollback test passed.
- [ ] One upgrade guide covers every **Included**, **Softened** and **Deferred** item in §7.1 with before/after HCL.
- [ ] Single API client (`github.com/cohesity/go-sdk`); TLS verification on by default; no SSH (or hardened SSH with a documented exception).
- [ ] Registry manifest `protocol_versions: ["6.0"]` (or `["5.0"]` if the protocol-5 alternative was chosen).

---

## Appendix A — Skeletons

### A.1 `main.go` (single release, protocol 6, no mux)

```go
var version = "dev"

func main() {
	var debug bool
	flag.BoolVar(&debug, "debug", false, "run with support for debuggers")
	flag.Parse()

	err := providerserver.Serve(context.Background(), provider.New(version), providerserver.ServeOpts{
		Address:         "registry.terraform.io/cohesity/cohesity",
		Debug:           debug,
		ProtocolVersion: 6,
	})
	if err != nil {
		log.Fatal(err)
	}
}
```

### A.2 Provider `Configure` with env fallback and TLS options

```go
func (p *cohesityProvider) Configure(ctx context.Context, req provider.ConfigureRequest, resp *provider.ConfigureResponse) {
	var cfg providerModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if resp.Diagnostics.HasError() {
		return
	}

	vip := valueOrEnv(cfg.ClusterVIP, "COHESITY_IP")
	user := valueOrEnv(cfg.ClusterUsername, "COHESITY_USERNAME")
	pass := valueOrEnv(cfg.ClusterPassword, "COHESITY_PASSWORD")
	domain := valueOrDefault(cfg.ClusterDomain, "LOCAL")
	if vip == "" || user == "" || pass == "" {
		resp.Diagnostics.AddError("Missing Cohesity credentials",
			"Set cluster_vip/cluster_username/cluster_password or COHESITY_IP/COHESITY_USERNAME/COHESITY_PASSWORD.")
		return
	}
	if cfg.InsecureSkipVerify.ValueBool() {
		resp.Diagnostics.AddWarning("TLS verification disabled",
			"insecure_skip_verify = true: the cluster certificate is not verified. Prefer ca_certificate.")
	}

	ctx = tflog.MaskFieldValuesWithFieldKeys(ctx, "password", "token")
	c, err := client.New(ctx, client.Config{VIP: vip, Username: user, Password: pass, Domain: domain,
		CACertPEM: cfg.CACertificate.ValueString(), InsecureSkipVerify: cfg.InsecureSkipVerify.ValueBool()})
	if err != nil {
		resp.Diagnostics.AddError("Unable to authenticate to Cohesity cluster", err.Error())
		return
	}
	resp.ResourceData = c
	resp.DataSourceData = c
}
```

### A.3 Preserving block syntax for a `MaxItems: 1` block

```go
Blocks: map[string]schema.Block{
	"retry_options": schema.ListNestedBlock{
		Validators: []validator.List{listvalidator.SizeAtMost(1)},
		NestedObject: schema.NestedBlockObject{
			Attributes: map[string]schema.Attribute{
				"retries": schema.Int64Attribute{
					Optional: true, Computed: true, Default: int64default.StaticInt64(3),
				},
				"retry_interval_mins": schema.Int64Attribute{
					Optional: true, Computed: true, Default: int64default.StaticInt64(5),
				},
			},
		},
	},
},
```

### A.4 Order-insensitive list (replaces `SuppressNodeIPsDiff`)

```go
func (v UnorderedStringListValue) ListSemanticEquals(ctx context.Context, other basetypes.ListValuable) (bool, diag.Diagnostics) {
	o, diags := other.ToListValue(ctx)
	if diags.HasError() {
		return false, diags
	}
	return sameElements(v.ListValue, o), nil
}
```

### A.5 Admin password required only on create (BC-07, softened)

```go
func (r *ngceClusterResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if !req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return // existing cluster or destroy: nothing to enforce
	}
	// Write-only values are only present in config, never in plan or state.
	var cfg ngceClusterModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &cfg)...)
	if cfg.AdminPassword.IsNull() && cfg.AdminPasswordWO.IsNull() {
		resp.Diagnostics.AddAttributeError(path.Root("admin_password"), "admin_password required",
			"A new cluster must be created with an admin password; the factory default is rotated during create.")
	}
}
```

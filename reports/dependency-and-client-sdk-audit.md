---
report: 001
date: 2026-12-15 12:32
branch: feature/plugin-framework-migration
scope: full repository (go.mod, go.sum, vendor/, cohesity/**, build tooling)
stacks: [Go, Terraform provider (terraform-plugin-sdk/v2)]
---

# Report 1 — Dependency, Library and Client-SDK Audit

## 1. Executive summary

| # | Finding | Impact | Action |
|---|---------|--------|--------|
| 1 | **Go toolchain is pinned to `go 1.22.0`** (EOL since Feb-2025). Current Go is **1.27.5** (1.26.12 is the oldest supported). The local default toolchain is even older (1.21.11, auto-switched). | 60 reachable standard-library CVEs (see Report 2). Current `terraform-plugin-framework` (1.25.0), `-mux` (1.25.0) and `-testing` (1.25.8) releases **require Go ≥ 1.25**, so the migration cannot start until the Go version moves. | Bump `go` directive to `1.26.0` (+ `toolchain go1.27.5`). |
| 2 | **`terraform-plugin-sdk/v2 v2.34.0`** is 7 minor releases behind (`v2.41.1`). | Carries old `grpc`, `x/net`, `x/crypto` with known CVEs. | Upgrade now; migrate to `terraform-plugin-framework v1.19.0` (Report 3). |
| 3 | **Three different ways of talking to the Cohesity API** (plus SSH): `management-sdk-go` (2019), `go-sdk` v2 (2025), hand-written `net/http` calls (v1 public, v1 private, v2), and SSH + `iris_cli`. Some resources mix 2–3 of them in a single CRUD cycle. | 4 separate auth code paths, a new token per CRUD call, TLS verification disabled in all of them, no timeouts on hand-written clients, inconsistent error handling. | Standardise on **`github.com/cohesity/go-sdk` v0.74.2** (only SDK that is maintained and complete; section 6). |
| 4 | **`github.com/cohesity/management-sdk-go v1.1.2`** — last release **2019-08-28**, no `go.mod`, APIMatic-generated, embeds a forked `unirest-go`, **hard-codes `InsecureSkipVerify: true`**, pulls `satori/go.uuid` and `apimatic/form` (2016). | Unmaintained, insecure-by-default, cannot be configured for TLS. | **Replace** with `go-sdk` (1:1 v1 equivalents exist for every call). |
| 5 | **`golang.org/x/crypto v0.23.0`** (direct; used for SSH) — 22 advisories, 8 reachable, incl. CVSS 9.1/10.0 SSH issues. | Directly used by `services/ssh_client.go`. | Upgrade to `v0.61.0`; long term remove SSH entirely (section 6.3). |
| 6 | **`github.com/golang-collections/collections`** — last commit 2013, unmaintained. Used for one BFS queue. | Dead dependency. | **Replace** with a slice (stdlib) — 10 lines. |
| 7 | **Deprecated/archived transitive modules** (`vmihailenco/msgpack` v4, `google.golang.org/appengine`, `github.com/golang/protobuf`, `mitchellh/*`, `opentracing-go`, `mongo-driver` v1, `imdario/mergo`, `satori/go.uuid`, `apimatic/form`). | Supply-chain hygiene; most disappear once SDKv2 / management-sdk-go are removed. | Resolved by items 2, 3, 4 and Framework migration. |
| 8 | **`vendor/` is committed** (6 495 files, 64 MB, last refreshed 2025-04-28). | Every bump touches thousands of files; vendored vulnerable code ships in the repo. | Remove `vendor/` and rely on `go.sum` + module proxy (or keep, but regenerate on every bump). |
| 9 | **Build/CI tooling is stale**: `.travis.yml` (Go 1.12.6, dead), `GNUmakefile` uses `GO111MODULE=off go get`, no PR CI (only a release workflow), no lint/vuln scanning. | No automated quality gate. | Replace with GitHub Actions: build, `go vet`, `golangci-lint`, `govulncheck`, unit + acceptance tests. |

**Validated upgrade path.** In a scratch copy (repo untouched) the full upgrade below was applied with Go 1.27.5:
`go-sdk v0.74.2`, `terraform-plugin-sdk/v2 v2.41.1`, `x/crypto v0.61.0`, `go-openapi/* latest`, `terraform-plugin-docs v0.25.0`, `goldmark v1.7.17`, `go 1.26.0`.
Result: **builds, unit tests pass, `govulncheck` reports "No vulnerabilities found", `osv-scanner` reports 0**. The only code change required is fixing 32 `log.Printf(err.Error())` calls that Go ≥ 1.24 `vet` (run automatically by `go test`) rejects as *non-constant format string*.

---

## 2. Toolchain and build baseline

| Item | Current | Latest / peer norm | Notes |
|------|---------|--------------------|-------|
| `go` directive (`go.mod`) | `1.22.0` | `1.25.0`–`1.27.x` (peers); framework requires ≥ 1.25.0, testing ≥ 1.25.8 | Go 1.22 EOL Feb-2025. |
| `toolchain` directive | none | `go1.26.x`/`go1.27.x` (AWS: `1.27.5`, Vault: `1.27.4`, Cloudflare: `1.27.3`) | Pin for reproducible builds. |
| Local default Go | `go1.21.11` (auto-switches to 1.22.0) | — | Developers need a modern Go. |
| `.travis.yml` | Go `1.12.6`, `GOFLAGS=-mod=vendor`, `make website-test` | GitHub Actions | Dead config — delete. |
| `.github/workflows/release.yml` | GoReleaser, SHA-pinned actions | same | Good (actions pinned by SHA). |
| PR CI | none | build + vet + lint + unit + vuln | Add. |
| `GNUmakefile` | `GO111MODULE=off go get misspell/golangci-lint`, `go test -i`, website targets for `hashicorp/terraform-website` | `go install tool@version`, `tfplugindocs` | Modernise. |
| `terraform-registry-manifest.json` | `protocol_versions: ["5.0"]` | `["6.0"]` for framework providers | Changes in Report 3. |
| `vendor/` | committed, 64 MB | not vendored | See finding 8. |
| Module path | `github.com/terraform-providers/terraform-provider-cohesity` | `github.com/cohesity/terraform-provider-cohesity` | Legacy org path; cosmetic, internal-only change. |

---

## 3. Complete dependency inventory

### 3.1 Direct dependencies (9)

| Module | Current | Latest | Released / status | Where used | Recommendation |
|--------|---------|--------|-------------------|-----------|----------------|
| `github.com/hashicorp/terraform-plugin-sdk/v2` | v2.34.0 | **v2.41.1** | Maintained, but HashiCorp recommends the Framework for all new work | All resources, provider, tests, `utils`, `services` (schema types leak into service layer) | **Update now → migrate to `terraform-plugin-framework` v1.19.0** |
| `github.com/hashicorp/terraform-plugin-docs` | v0.19.4 | **v0.25.0** | Maintained | `tools/tools.go`, `go:generate` | **Update** (pin `goldmark ≥ v1.7.17` — GO-2026-5320 XSS) |
| `github.com/cohesity/go-sdk` | v0.72.2101 | **v0.74.2** (2026-05-19) | Maintained (last push 2026-05-25); go-swagger generated; v1 + v2 APIs in one module; **no LICENSE file in repo** | `services/http_client_v2.go`, backup policy, netapp, snmp, smtp, syslog delete, VMware job lookups, NGCE cluster info | **Update and make it the only SDK.** Drop-in: provider builds unchanged against v0.74.2. |
| `github.com/cohesity/management-sdk-go` | v1.1.2 | v1.1.2 (2019-08-28) | **Unmaintained** (7+ years), no `go.mod`, APIMatic generator, forked `unirest-go`, TLS verification hard-disabled | `source_vmware`, `job_vmware`, `job_run`, acceptance tests | **Replace** with `go-sdk` v1 client (1:1 equivalents) |
| `github.com/go-openapi/runtime` | v0.28.0 | **v0.34.0** | Maintained | `http_client_v2.go` (bearer auth, transport) | **Update** (removes `opentracing-go`) |
| `github.com/go-openapi/strfmt` | v0.23.0 | **v0.28.0** | Maintained | `http_client_v2.go` | **Update** |
| `github.com/go-openapi/swag` | v0.23.1 | **v0.30.0** | Maintained | `netappsource_helper.go` (JSON marshal) | **Update** (or replace with `encoding/json`) |
| `github.com/golang-collections/collections` | 2013 pseudo-version | none | **Unmaintained since 2013** | `resource_cohesity_job_vmware.go` (`queue.New()`) | **Replace** with a `[]interface{}` slice queue |
| `golang.org/x/crypto` | v0.23.0 | **v0.61.0** | Maintained; **22 advisories at current version** (CVSS up to 10.0) | `services/ssh_client.go`, NGCE helpers | **Update immediately**; remove SSH use long-term |

### 3.2 Indirect dependencies (91) — current → latest, origin, status

Legend: **V** = has known vulnerabilities at current version (Report 2), **A** = upstream archived / deprecated / unmaintained, **T** = tooling only (docs generator, tests), not linked into the provider binary.

| Module | Current → Latest | Pulled in by | Flags / notes |
|--------|------------------|--------------|---------------|
| `golang.org/x/net` | v0.23.0 → v0.65.0 | SDKv2, grpc, go-openapi | **V** (22 advisories, 10 reachable) |
| `google.golang.org/grpc` | v1.63.2 → v1.86.0 | SDKv2 → go-plugin | **V** (5 advisories incl. CVSS 9.1 auth bypass; 4 reachable) |
| `golang.org/x/text` | v0.15.0 → v0.45.0 | x/net, SDKv2 | **V** |
| `golang.org/x/sys` | v0.20.0 → v0.51.0 | many | **V** (Windows only) |
| `golang.org/x/mod` | v0.17.0 → v0.44.0 | terraform-plugin-docs, hc-install | **V**, **T** |
| `golang.org/x/sync` | v0.6.0 → v0.25.0 | go-openapi | |
| `golang.org/x/tools` | v0.13.0 → v0.54.0 | docs | **T** |
| `golang.org/x/exp` | 2023-06 → 2026-12 | docs | **T**; unstable API |
| `go.mongodb.org/mongo-driver` | v1.14.0 → v1.17.10 | go-openapi/strfmt (bson ObjectId) | **V** (GSSAPI OOB read); v1 line in maintenance — newer strfmt drops it |
| `go.opentelemetry.io/otel{,/metric,/trace}` | v1.24.0 → v1.48.0 | go-openapi/runtime | **V** (baggage amplification) |
| `github.com/cloudflare/circl` | v1.3.7 → v1.6.5 | ProtonMail/go-crypto (hc-install) | **V**, **T** |
| `github.com/yuin/goldmark` | v1.7.1 → v1.8.7 | terraform-plugin-docs | **V** (XSS), **T** |
| `github.com/ProtonMail/go-crypto` | v1.1.0-**alpha**.2 → v1.5.2 | hc-install (SDKv2 test harness) | pre-release pin; **T** |
| `github.com/satori/go.uuid` | v1.2.0 → none | management-sdk-go/unirest-go | **A** — abandoned; known weak-randomness history (CVE-2021-3538 on master). Removed with management-sdk-go |
| `github.com/apimatic/form` | 2016 pseudo → none | management-sdk-go/unirest-go | **A** — abandoned (2016). Removed with management-sdk-go |
| `github.com/vmihailenco/msgpack` | v4.0.4+incompatible → none | `hashicorp/go-cty` (SDKv2) | **A** — v4 unmaintained; removed by Framework (uses `terraform-plugin-go` + msgpack/v5) |
| `google.golang.org/appengine` | v1.6.8 → none | msgpack v4 | **A** — deprecated (App Engine v1 bundled services) |
| `github.com/golang/protobuf` | v1.5.4 → none | go-plugin | **A** — superseded by `google.golang.org/protobuf` |
| `github.com/mitchellh/mapstructure` | v1.5.0 → none | SDKv2 `helper/schema` | **A** — archived 2024 (successor `go-viper/mapstructure`). Ubiquitous in peers via SDKv2; disappears with Framework |
| `github.com/mitchellh/copystructure`, `reflectwalk`, `go-testing-interface`, `go-wordwrap` | various → none / v1.0.1 | SDKv2, sprig | **A** — author archived repos 2024 |
| `github.com/opentracing/opentracing-go` | v1.2.0 → none | go-openapi/runtime v0.28 | **A** — project archived (replaced by OpenTelemetry) |
| `github.com/imdario/mergo` | v0.3.15 → v1.0.2 | sprig (docs) | **A**/renamed to `dario.cat/mergo`; **T** |
| `github.com/hashicorp/go-cty` | 2020 pseudo → v1.5.0 | SDKv2 | Legacy fork of `zclconf/go-cty`, only used by SDKv2 |
| `github.com/hashicorp/terraform-plugin-go` | v0.23.0 → v0.31.0 | SDKv2 | becomes direct with Framework |
| `github.com/hashicorp/terraform-plugin-log` | v0.9.0 → v0.11.0 | SDKv2 | becomes direct (replace `log.Printf` with `tflog`) |
| `github.com/hashicorp/go-plugin` | v1.6.0 → v1.8.0 | SDKv2 | |
| `github.com/hashicorp/go-hclog` | v1.5.0 → v1.6.3 | SDKv2 | |
| `github.com/hashicorp/hcl/v2` | v2.20.1 → v2.25.0 | SDKv2 | |
| `github.com/zclconf/go-cty` | v1.14.4 → v1.20.0 | SDKv2, hcl | |
| `github.com/hashicorp/hc-install` | v0.7.0 → v0.10.1 | SDKv2 test harness | **T** |
| `github.com/hashicorp/terraform-exec` | v0.21.0 → v0.26.0 | test harness | **T** |
| `github.com/hashicorp/terraform-json` | v0.22.1 → v0.29.0 | test harness | **T** |
| `github.com/hashicorp/terraform-registry-address` | v0.2.3 → v0.5.1 | SDKv2 | |
| `github.com/hashicorp/terraform-svchost` | v0.1.1 → v0.2.1 | SDKv2 | |
| `github.com/hashicorp/yamux` | v0.1.1 → v0.1.2 | go-plugin | |
| `github.com/hashicorp/go-version` | v1.7.0 → v1.9.0 | SDKv2 | |
| `github.com/hashicorp/go-uuid` | v1.0.3 → v1.0.4 | SDKv2 | |
| `github.com/hashicorp/cli` | v1.1.6 → v1.1.7 | docs | **T** |
| `github.com/hashicorp/go-checkpoint`, `go-cleanhttp`, `go-multierror`, `errwrap`, `logutils` | latest | SDKv2 | ok |
| `github.com/go-openapi/analysis` | v0.23.0 → v1.0.3 | go-openapi | major bump upstream |
| `github.com/go-openapi/errors` | v0.22.1 → v0.22.9 | go-sdk | |
| `github.com/go-openapi/jsonpointer` | v0.21.0 → v1.0.4 | go-openapi | |
| `github.com/go-openapi/jsonreference` | v0.21.0 → v1.0.4 | go-openapi | |
| `github.com/go-openapi/loads` | v0.22.0 → v0.26.0 | go-openapi | |
| `github.com/go-openapi/spec` | v0.21.0 → v1.0.3 | go-openapi | |
| `github.com/go-openapi/validate` | v0.24.0 → v1.0.5 | go-sdk | |
| `github.com/asaskevich/govalidator` | 2023 pseudo → none | go-openapi | low activity |
| `github.com/mailru/easyjson` | v0.9.0 → v0.9.2 | go-openapi | |
| `github.com/josharian/intern` | v1.0.0 | easyjson | ok |
| `github.com/oklog/ulid` | v1.3.1 | strfmt | ok |
| `github.com/oklog/run` | v1.0.0 → v1.2.0 | go-plugin | |
| `github.com/google/uuid` | v1.6.0 | go-openapi | ok |
| `github.com/google/go-cmp` | v0.6.0 → v0.7.0 | SDKv2 | |
| `github.com/go-logr/logr` | v1.4.1 → v1.4.4 | otel | |
| `github.com/go-logr/stdr` | v1.2.2 | otel | ok |
| `github.com/agext/levenshtein` | v1.2.2 → v1.2.3 | hcl | |
| `github.com/apparentlymart/go-textseg/v15` | v15.0.0 | hcl | ok |
| `github.com/fatih/color`, `mattn/go-colorable`, `mattn/go-isatty`, `mattn/go-runewidth` | older → latest | SDKv2/docs | minor bumps |
| `github.com/vmihailenco/msgpack/v5`, `tagparser/v2` | latest | terraform-plugin-go | ok |
| `google.golang.org/protobuf` | v1.34.0 → v1.36.12 | grpc | |
| `google.golang.org/genproto/googleapis/rpc` | 2024-02 → 2026-12 | grpc | |
| `github.com/BurntSushi/toml` | v1.2.1 → v1.6.0 | docs | **T** |
| `github.com/Kunde21/markdownfmt/v3` | v3.1.0 | docs | **T** |
| `github.com/Masterminds/goutils`, `semver/v3` (v3.2.0 → v3.5.0), `sprig/v3` (v3.2.3 → v3.3.0) | | docs | **T** |
| `github.com/armon/go-radix`, `bgentry/speakeasy` (→ v0.2.0), `posener/complete` | | hashicorp/cli | **T** |
| `github.com/bmatcuk/doublestar/v4` | v4.6.1 → v4.10.7 | docs | **T** |
| `github.com/huandu/xstrings` | v1.3.3 → v1.6.10 | sprig | **T** |
| `github.com/shopspring/decimal` | v1.3.1 → v1.6.0 | sprig | **T** |
| `github.com/spf13/cast` | v1.5.0 → v1.10.0 | sprig | **T** |
| `github.com/yuin/goldmark-meta`, `go.abhg.dev/goldmark/frontmatter` (→ v0.3.0) | | docs | **T** |
| `gopkg.in/yaml.v2` (v2.3.0 → v2.4.0), `gopkg.in/yaml.v3` | | docs / go-openapi | |

### 3.3 What disappears after the planned changes

| Change | Modules removed from the graph |
|--------|--------------------------------|
| Replace `management-sdk-go` | `management-sdk-go`, `satori/go.uuid`, `apimatic/form` |
| Replace `golang-collections` | `golang-collections/collections` |
| Upgrade `go-openapi/*` to latest | `opentracing-go`, old `mongo-driver` usage paths |
| Migrate SDKv2 → Framework (and `terraform-plugin-testing` for tests) | `terraform-plugin-sdk/v2`, `hashicorp/go-cty`, `vmihailenco/msgpack` v4, `google.golang.org/appengine`, `mitchellh/mapstructure`, `mitchellh/copystructure`, `mitchellh/reflectwalk` (from the provider binary) |
| Remove SSH (REST-only cluster/vault ops) | `golang.org/x/crypto/ssh` usage (module may remain transitively) |

---

## 4. Comparison with widely used providers

Data pulled from each project's `go.mod` on the default branch (2026-12-15).

| Provider | Go | plugin-framework | framework-validators | plugin-sdk/v2 | plugin-mux | plugin-testing | plugin-log | x/crypto | API client library |
|----------|----|------------------|----------------------|---------------|------------|----------------|------------|----------|--------------------|
| hashicorp/aws | 1.27.5 | v1.19.0 | v0.19.0 | v2.41.1 | v0.23.1 | v1.16.0 | v0.11.0 | v0.59.0 | `aws-sdk-go-v2` (single SDK) |
| hashicorp/azurerm | 1.26.11 | v1.19.0 | v0.19.0 | v2.41.1 | v0.23.1 | v1.16.0 | v0.11.0 | v0.58.0 | `hashicorp/go-azure-sdk` (single, generated) |
| hashicorp/google | 1.26.0 | v1.19.0 | v0.19.0 | v2.40.1 | v0.23.1 | v1.16.0 | v0.11.0 | v0.58.0 | `google.golang.org/api` |
| hashicorp/kubernetes | 1.26.3 | v1.16.1 | v0.18.0 | v2.38.2 | v0.20.0 | v1.13.3 | v0.10.0 | v0.55.0 | `k8s.io/client-go` |
| hashicorp/helm | 1.25.8 | v1.16.0 | v0.13.0 | (indirect) | — | v1.13.0 | v0.9.0 | v0.52.0 | `helm.sh/helm/v3` |
| hashicorp/vault | 1.27.4 | v1.19.0 | v0.19.0 | v2.41.1 | v0.23.1 | v1.16.0 | v0.11.0 | v0.59.0 | `hashicorp/vault/api` |
| hashicorp/random | 1.26.8 | v1.19.0 | v0.19.0 | (indirect) | — | v1.16.0 | v0.10.0 | v0.59.0 | n/a |
| hashicorp/tls | 1.26.10 | v1.19.0 | v0.19.0 | (indirect) | — | v1.16.0 | v0.11.0 | v0.59.0 | n/a |
| hashicorp/http | 1.26.10 | v1.19.0 | v0.19.0 | (indirect) | — | v1.16.0 | v0.11.0 | v0.58.0 | `go-retryablehttp` |
| cloudflare/cloudflare | 1.27.3 | v1.19.0 | v0.17.0 | v2.40.1 | — | v1.16.0 | v0.10.0 | v0.58.0 | `cloudflare-go/v7` (generated) |
| DataDog/datadog | 1.26.0 | v1.19.0 | v0.18.0 | v2.40.0 | v0.23.0 | v1.16.0 | v0.10.0 | v0.59.0 | `datadog-api-client-go/v2` (OpenAPI generated) |
| NetApp/netapp-ontap | 1.25.8 | v1.19.0 | v0.19.0 | v2.40.0 | — | — | v0.10.0 | v0.55.0 | own REST client |
| PaloAltoNetworks/panos | 1.26.9 | v1.16.1 | v0.19.0 | (indirect) | — | v1.13.3 | v0.9.0 | v0.57.0 | `pango` (single SDK) |
| vmware/vsphere | 1.26.10 | — | — | v2.41.1 | — | v1.16.0 | v0.10.0 | v0.58.0 | `govmomi` (single SDK) |
| integrations/github | 1.27 | — | — | v2.41.1 | — | v1.16.0 | v0.11.0 | v0.59.0 | `go-github/v92` (single SDK) |
| **cohesity (this repo)** | **1.22.0** | **—** | **—** | **v2.34.0** | **—** | **— (uses deprecated SDKv2 `helper/resource`)** | **v0.9.0 (indirect, unused)** | **v0.23.0** | **2 SDKs + raw HTTP + SSH** |

**Observations**

1. **Go version:** every peer is on Go 1.25–1.27; this repo is two years behind.
2. **Framework adoption:** 13/15 peers depend on `terraform-plugin-framework` (v1.19.0 for most); only vSphere and GitHub are still SDKv2-only. HashiCorp's own large providers (AWS, AzureRM, Google, Vault) run **mux** (`terraform-plugin-mux`) to serve SDKv2 and Framework resources side by side because they have hundreds of resources. With 12 resources and a single-release constraint, this provider does not need mux (Report 3 §1).
3. **Testing:** 14/15 peers use **`terraform-plugin-testing`** (v1.13–v1.16). This repo still uses `terraform-plugin-sdk/v2/helper/resource` with the deprecated `Providers` field (staticcheck SA1019 ×3).
4. **Logging:** peers use `terraform-plugin-log` (`tflog`) for structured, filterable, maskable logs; this repo uses `log.Printf` + `fmt.Printf` to stdout.
5. **One API client per provider:** every peer standardises on a single (usually generated) client library. None mixes two generations of SDK with hand-rolled HTTP and SSH.
6. **HTTP hygiene:** peers use `go-cleanhttp`/`go-retryablehttp` (timeouts, retries, proxy support) — this repo builds a brand-new `http.Client{Timeout: 0, InsecureSkipVerify: true}` per request.

---

## 5. Packages to update or replace (prioritised)

### 5.1 Must do (security / unblockers)

| Priority | Package | From → To | Reason | Effort |
|----------|---------|-----------|--------|--------|
| P0 | Go toolchain | 1.22.0 → `go 1.26.0`, `toolchain go1.27.5` | 60 reachable stdlib CVEs; required by every current plugin library | S — fix 32 `log.Printf(err.Error())` vet errors (`log.Print(err)` / `log.Printf("%s", err)`) |
| P0 | `golang.org/x/crypto` | v0.23.0 → v0.61.0 | SSH CVEs reachable from `ssh_client.go` | XS |
| P0 | `terraform-plugin-sdk/v2` | v2.34.0 → v2.41.1 | Pulls patched `grpc`/`x/net`; interim until Framework | XS |
| P0 | `google.golang.org/grpc`, `golang.org/x/net`, `x/text`, `x/sys` | via `go get -u` | CVEs (grpc CVSS 9.1) | XS (transitive) |
| P1 | `github.com/cohesity/go-sdk` | v0.72.2101 → v0.74.2 | Latest; drop-in (verified) | XS |
| P1 | `go-openapi/runtime`, `strfmt`, `swag` | → v0.34.0 / v0.28.0 / v0.30.0 | Removes archived `opentracing-go`, newer otel | XS (verified builds) |
| P1 | `terraform-plugin-docs` | v0.19.4 → v0.25.0 (+ `goldmark` v1.7.17) | goldmark XSS (tooling) | XS |

### 5.2 Replace (maintenance-mode / abandoned)

| Package | Status | Replacement | Effort |
|---------|--------|-------------|--------|
| `github.com/cohesity/management-sdk-go` | Abandoned 2019, no modules, TLS forced off | `github.com/cohesity/go-sdk` v1/v2 clients (section 6) | M — 3 resources + 3 acceptance tests |
| `github.com/golang-collections/collections` | Abandoned 2013 | stdlib slice queue | XS |
| `github.com/hashicorp/terraform-plugin-sdk/v2` | Maintenance; HashiCorp directs new development to the Framework | `terraform-plugin-framework` v1.19.0 + `-validators` v0.19.0 (+ `-timeouts` v0.7.0, `-nettypes` v0.3.0) | L — Report 3 |
| `terraform-plugin-sdk/v2/helper/resource` (tests) | Deprecated test harness (`Providers` field deprecated) | `github.com/hashicorp/terraform-plugin-testing` v1.16.0 | S |
| `log` / `fmt.Printf` | Unstructured, prints to plugin stdout | `github.com/hashicorp/terraform-plugin-log` v0.11.0 (`tflog` with field masking) | S |
| Hand-written `net/http` helpers (`http_client_v1.go`, `gcpsource_helper.go`, notification/syslog helpers) | No timeouts, TLS off, no retries, duplicated | go-sdk typed operations over one shared, configured `http.Client` (`go-cleanhttp` / `go-retryablehttp` transport) | M |
| SSH + `iris_cli` (`ssh_client.go`, NGCE helpers, GCP external target) | Shell-string command building, host-key checks off, needs `support` password | go-sdk REST: `clusters.CreateCloudCluster`/`ExpandCloudCluster`, `clusters.MarkNodeForRemoval`, `nodes.RemoveNode`, `vaults.CreateVault` or v2 `external_target.CreateExternalTarget`, `principals.UpdateLinuxCredentials` | L (needs validation on NGCE images) |
| `github.com/go-openapi/swag` (direct use) | Fine but unnecessary | `encoding/json` | XS |

---

## 6. Client-SDK inconsistency analysis

### 6.1 What each resource uses today

| Resource | `management-sdk-go` (v1 API, 2019) | `go-sdk` v2 client | Raw HTTP — v1 public API | Raw HTTP — v1 private `/irisservices/api/v1/backupsources` | Raw HTTP — v2 API | SSH + `iris_cli` |
|----------|:---:|:---:|:---:|:---:|:---:|:---:|
| `cohesity_source_vmware` | ✔ (register, list, update, unregister) | | | | | |
| `cohesity_job_vmware` | ✔ (jobs, sources, policy & view-box lookup on **update**) | ✔ (policy & storage-domain lookup on **create**) | ✔ (token for v2) | | | |
| `cohesity_job_run` | ✔ (jobs, runs, run, cancel) | | | | | |
| `cohesity_ngce_cluster` | | ✔ (`GetCluster`, `UpdateCluster`) | ✔ (`accessTokens`, `users/linuxPassword`, `linuxSupportUserSudoAccess`) | | | ✔ (create script, `cluster status`, `cloud-join`, `node rm`) |
| `cohesity_gcp_external_target` | | | | | | ✔ (SCP-style file push + `vault create`) |
| `cohesity_source_netapp` | | ✔ (register, get, update) | ✔ (DELETE `/public/protectionSources/{id}`) | | | |
| `cohesity_source_gcp` | | | ✔ (token, DELETE) | ✔ (add, get, update) | | |
| `cohesity_configure_snmp` | | ✔ | ✔ (token) | | | |
| `cohesity_configure_smtp` | | ✔ | ✔ (token) | | | |
| `cohesity_syslog_server` | | ✔ (delete only) | ✔ (token) | | ✔ (create, get, update) | |
| `cohesity_configure_notification_rules` | | | ✔ (create, update, delete) | | ✔ (get) | |
| `cohesity_backup_policy` | | ✔ | ✔ (token) | | | |

**Consequences of the mix**

| Concern | Detail |
|---------|--------|
| 4 authentication paths | `management-sdk-go` `Authorize()`, `services.GetAccessToken` (raw v1), `NewCohesityClientV2` (raw token + go-sdk), `GetAccessTokenV2` (dead code). A new token is minted on **every** Create/Read/Update/Delete call — a `terraform plan` over 12 resources creates ≥ 12 sessions. |
| 3 HTTP stacks, all with TLS verification disabled | `unirest-go` (forced `InsecureSkipVerify`), `initHttpClientInstance()` (`InsecureSkipVerify: true`, `Timeout: 0`), go-openapi runtime (wraps the same insecure client). No way for users to supply a CA. |
| Inconsistent error semantics | go-sdk returns typed errors; raw helpers return status codes checked against hand-picked values (e.g. syslog GET expects **202**); management SDK errors are logged and replaced by generic messages. |
| Mixed API generations inside one resource | `cohesity_job_vmware` looks up the policy with v2 on create but with v1 on update — two code paths that can resolve the same name differently. |
| Model duplication | `gcpsource_helper.go` and `notification_config_helper.go` re-declare structs (`PrivateGcpCredentials`, `NotificationRule`, …) that already exist in go-sdk `v1/models`. |

### 6.2 SDK completeness comparison

| Criterion | `github.com/cohesity/go-sdk` v0.74.2 | `github.com/cohesity/management-sdk-go` v1.1.2 |
|-----------|-----------------------------------|-----------------------------------------------|
| Last release | **2026-05-19** (repo push 2026-05-25) | 2019-08-28 (repo push 2024-05-14, no release) |
| Cluster compatibility | Compatibility matrix published per cluster version in the README (7.1.2_u2 … 7.2.x at v0.72.x) | No compatibility matrix; 2019-era v1 API surface |
| API coverage | **v1: 76 API groups / 564 operations / 2 001 models; v2: 63 API groups / 698 operations** | v1 only: ~45 API groups / 362 operations / 399 models |
| Generator | go-swagger (OpenAPI 2) — same as many peer SDKs | APIMatic (proprietary), embedded `unirest-go` fork |
| Go modules | Yes (`go 1.20` in its go.mod) | **No `go.mod`** (pseudo-module) |
| Transport configurability | Any `http.Client` / `runtime.ClientTransport` (TLS, proxy, timeouts, retries) | `SetSkipSSL(true)` hard-coded in both constructors; fixed 10 s header timeout |
| Auth | v1 `access_tokens.GenerateAccessToken`, v2 `access_token.CreateAccessToken`, API-key header supported | username/password `Authorize()` only |
| `context.Context` support | Yes (`params.WithContext(ctx)`) | No |
| Endpoints the provider needs (table 6.3) | **All present** | Only source/job/run/policy/view-box subset |
| License | **No LICENSE file** in the repo (compliance gap — Cohesity should add one) | Apache-2.0 LICENSE file present |

**Decision:** standardise on **`github.com/cohesity/go-sdk` (v0.74.2)**. It is the only one that is maintained, module-aware, context-aware, transport-configurable, and it covers 100 % of the endpoints the provider calls today — including the ones currently done over raw HTTP and SSH. Prefer the **v2** client wherever an equivalent exists and use the **v1** client (same module, same go-openapi runtime, same auth token) for v1-only endpoints.

### 6.3 Call-by-call replacement map (all verified to exist in go-sdk v0.74.2)

| Current call (file) | go-sdk replacement |
|---------------------|--------------------|
| `management-sdk-go` `NewCohesitySdkClient` (all mgmt resources) | One shared client built in provider `Configure`: v2 `access_token.CreateAccessToken` → cached bearer token (`httptransport.BearerToken`) reused by v1 and v2 clients |
| `ProtectionSources().CreateRegisterProtectionSource` (source_vmware) | v1 `protection_sources.RegisterProtectionSource` (same model) — or v2 `source.RegisterProtectionSource` (`vmwareParams`) |
| `ProtectionSources().ListProtectionSources` / `ListProtectionSourcesRootNodes` | v1 `protection_sources.ListProtectionSources` / `ListProtectionSourcesRootNodes` (v2 `source.GetProtectionSources` existed in v0.74.2 but was removed from the 7.5 SDK; use v1) |
| `ProtectionSources().UpdateProtectionSource` / `DeleteUnregisterProtectionSource` | v1 `protection_sources.UpdateProtectionSource` / `UnregisterProtectionSource` (v2: `source.UpdateProtectionSourceRegistration` / `DeleteProtectionSourceRegistration`) |
| `ProtectionJobs().Create/Get/Update/Delete/CreateRunProtectionJob` (job_vmware, job_run) | v1 `protection_jobs.CreateProtectionJob/GetProtectionJobs/UpdateProtectionJob/DeleteProtectionJob/RunProtectionJob` (modern equivalent: v2 `protection_group.*` — **changes resource ID format**, see 6.4) |
| `ProtectionRuns().GetProtectionRuns` / `CreateCancelProtectionJobRun` (job_run) | v1 `protection_runs.GetProtectionRuns` / `CancelProtectionJobRun` (v2: `protection_group` run APIs) |
| `ProtectionPolicies().GetProtectionPolicies` (job_vmware update) | v2 `policy.GetProtectionPolicies` (already used on create) |
| `ViewBoxes().GetViewBoxes` (job_vmware update) | v2 `storage_domain.GetStorageDomains` (already used on create) |
| Raw `POST /irisservices/api/v1/public/accessTokens` (`http_client_v1.go`) | v2 `access_token.CreateAccessToken` (or v1 `access_tokens.GenerateAccessToken`) |
| Raw `PUT /public/users/linuxPassword` (NGCE) | v1 `principals.UpdateLinuxCredentials` |
| Raw `PUT /public/users/linuxSupportUserSudoAccess` (NGCE) | v1 `principals.LinuxSupportUserSudoAccess` |
| Raw `POST/GET/PUT /irisservices/api/v1/backupsources` (source_gcp, private API) | v1 `backup_sources.RegisterBackupSource` / `GetBackupEntityByID` / `UpdateBackupSourceAccessInfo` (models `PrivateGcpCredentials`, `NexusCloudCredentials` exist in `v1/models`) — or v2 `source.RegisterProtectionSource` with GCP params |
| Raw `DELETE /public/protectionSources/{id}` (source_gcp, source_netapp) | v2 `source.DeleteProtectionSourceRegistration` (or v1 `protection_sources.UnregisterProtectionSource`) |
| Raw `POST/PUT/DELETE /public/alertNotificationRules` + `GET /v2/alerts/config/notification-rules` | v2 `alert.CreateAlertNotificationRule` / `UpdateAlertNotificationRule` / `RemoveAlertNotificationRule` / `GetAlertNotificationRules` (v1: `alerts.*NotificationRule*`) |
| Raw `POST/GET/PUT /v2/syslog` | v2 `syslog.AddSyslogServer` / `GetSyslogServerByID` / `UpdateSyslogServerByID` (delete already `RemoveSyslogServer`) |
| SSH `iris_cli cluster cloud-create` (script upload + exec) | v1 `clusters.CreateCloudCluster` (v2 `platform.CreateCluster`) against a free node |
| SSH `iris_cli cluster status` | v1/v2 `GetClusterStatus` / v2 `platform.GetCluster` |
| SSH `iris_cli cluster cloud-join node-ips=…` | v1 `clusters.ExpandCloudCluster` (+ `ListFreeNodes`) |
| SSH `iris_cli node rm id=…` | v1 `clusters.MarkNodeForRemoval` / v1 `nodes.RemoveNode` |
| SSH file push + `iris_cli vault create … vault-type=Google` (gcp_external_target) | v2 `external_target.CreateExternalTarget` with `ArchivalGcpExternalTargetParams` (or v1 `vaults.CreateVault`) — key material sent in the request body over TLS, nothing left on disk |

### 6.4 Caveats when consolidating

| Topic | Detail | Breaking? |
|-------|--------|-----------|
| v1 jobs vs v2 protection groups | Keeping v1 `protection_jobs` keeps numeric IDs (state/import compatible). Moving `cohesity_job_vmware` to v2 `protection_group` changes the ID to `clusterId:incarnationId:jobId` — needs a state upgrader (or a new resource `cohesity_protection_group_vmware`). | Only if switched to v2 |
| TLS configurability | Introduce provider attributes `insecure_skip_verify` and `ca_certificate`/`ca_certificate_file`. Verification is **on by default** in the single migration release (v3.0.0); users with self-signed cluster certs set `ca_certificate` or `insecure_skip_verify = true` (warning emitted). | Breaking, shipped in v3.0.0 (Report 3 BC-05) |
| NGCE without SSH | REST cluster-create must be validated on the NGCE image (free-node API reachability, default credentials). Removing SSH also removes the `support_password` requirement for normal operation. | Behavioural (improvement) |
| GCP external target via REST | Attribute `client_private_key_file_path` can stay (provider reads the file locally and sends contents) — schema-compatible. | No |
| Single shared client | Token cached in provider `Configure` and refreshed on 401; all CRUD functions receive the client instead of `utils.Config`. | No (internal) |
| go-sdk license | Ask the go-sdk owners to add a LICENSE before the provider (MPL-2.0) depends on it exclusively. | No |

### 6.5 Proposed target `go.mod` (direct requirements)

```go
go 1.26.0

toolchain go1.27.5

require (
	github.com/cohesity/go-sdk v0.74.2
	github.com/go-openapi/runtime v0.34.0
	github.com/go-openapi/strfmt v0.28.0
	github.com/hashicorp/go-cleanhttp v0.5.2
	github.com/hashicorp/terraform-plugin-docs v0.25.0
	github.com/hashicorp/terraform-plugin-framework v1.19.0
	github.com/hashicorp/terraform-plugin-framework-nettypes v0.3.0      // IP address types/validation
	github.com/hashicorp/terraform-plugin-framework-timeouts v0.7.0      // long-running cluster / job ops
	github.com/hashicorp/terraform-plugin-framework-validators v0.19.0
	github.com/hashicorp/terraform-plugin-go v0.31.0
	github.com/hashicorp/terraform-plugin-log v0.11.0
	github.com/hashicorp/terraform-plugin-testing v1.16.0
	golang.org/x/crypto v0.61.0                                          // only until SSH is removed
)
```

---

## 7. How this was produced

| Step | Tool / method | Network use |
|------|---------------|-------------|
| Inventory | `go.mod`, `vendor/modules.txt`, `go mod why -m`, import graph | none |
| Latest versions | `go list -m -u all` (Go 1.27.5), `go list -m -versions` | module paths only, to `proxy.golang.org` |
| SDK completeness | Counted generated client operations/models in the module cache for go-sdk v0.72.2101/v0.74.2 and management-sdk-go v1.1.2; grep for each endpoint | module download only |
| Peer comparison | Public `go.mod` files of 15 providers from GitHub | read-only public fetch |
| Upgrade validation | Scratch copy in `/tmp` — `go get -u`, build, `go vet`, `go test`, `govulncheck`, `osv-scanner` (offline DB) | module downloads only; no repository code transmitted |

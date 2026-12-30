# terraform-provider-ohauthcat

The Terraform provider for [OhAuthCat](https://ohauthcat.com): manage organizations, domains, SSO connections (SAML and OIDC), SCIM directories, webhooks, sign-in policies, role assignment rules, portal profiles, branding, log streams and custom domains as code. It is a thin client over the public management API (`https://api.ohauthcat.com/v1`). Provider address: `registry.terraform.io/ohauthcat/ohauthcat` (published from [github.com/ohauthcat/terraform-provider-ohauthcat](https://github.com/ohauthcat/terraform-provider-ohauthcat)).


## Install

The provider is on the [Terraform Registry](https://registry.terraform.io/providers/ohauthcat/ohauthcat/latest):

```hcl
terraform {
  required_providers {
    ohauthcat = {
      source  = "ohauthcat/ohauthcat"
      version = "~> 1.0"
    }
  }
}
```


## Getting started
Prerequisites: Go 1.26 toolchain (fetched automatically from `go.mod`), Terraform ≥ 1.8 on `PATH` for tests.

```sh
make build                      # bin/terraform-provider-ohauthcat
make test PKG=./internal/...    # unit tests against the fake API
```

Using a local build:

```hcl
# ~/.terraformrc
provider_installation {
  dev_overrides { "ohauthcat/ohauthcat" = "/absolute/path/to/terraform-provider-ohauthcat/bin" }
  direct {}
}
```

```hcl
provider "ohauthcat" {}   # reads OHAUTHCAT_API_KEY

resource "ohauthcat_organization" "acme" {
  name        = "Acme"
  external_id = "acme"
}
```

## Commands

| Target | Does |
|---|---|
| `make build` | Builds `bin/terraform-provider-ohauthcat` |
| `make fmt` | `go fmt` + `goimports` |
| `make vet` | `go vet ./...` |
| `make lint` | `golangci-lint run` |
| `make vuln` | `govulncheck ./...` |
| `make test PKG=./internal/x/...` | Targeted tests; refuses to run without `PKG` |
| `make testacc PKG=…` | Acceptance tests (`TF_ACC=1`) against a local core stack only |
| `make docs` | Regenerates `docs/` with `tfplugindocs` |
| `make check-docs` | Regenerates and fails on drift |
| `make licenses` | Dependency licence check |
| `make third-party-licenses` | Writes `THIRD_PARTY_LICENSES` |
| `make check-spec` | For maintainers: compares the pinned API specification with the current one |

## Project layout
- `main.go`: provider server entry point.
- `internal/client/`: typed management API client.
- `internal/provider/`: provider, resources, data sources and their tests.
- `examples/`: HCL examples used by the docs generator.
- `docs/`: Registry documentation (generated).
- `spec/`: pinned OpenAPI spec and its source commit.
- `scripts/`: licence gate and spec pin check.
- `templates/`: docs generator templates.

## Configuration

| Setting | Env var | Default |
|---|---|---|
| `api_key` | `OHAUTHCAT_API_KEY` | required, sensitive |
| `base_url` | `OHAUTHCAT_BASE_URL` | `https://api.ohauthcat.com` |

## Tech stack
- Go 1.26 (`toolchain go1.26.12`).
- `terraform-plugin-framework` 1.19, `terraform-plugin-go` 0.31, `terraform-plugin-log` 0.11 (MPL-2.0, approved for this repo; see `THIRD_PARTY_LICENSES`).
- `terraform-plugin-testing` for unit and acceptance tests; `terraform-plugin-docs` for docs (dev only).

## Testing and quality gates
CI runs format, vet, lint, govulncheck, licences, docs drift and targeted tests. Run one test: `make test PKG=./internal/provider/... RUN=TestOrganization`.


## Licence
Mozilla Public License 2.0; see [LICENSE](LICENSE).

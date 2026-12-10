# Terraform and OpenTofu provider

Terraform and OpenTofu provider for [Levelrail](https://levelrail.com), an open source self-hosted PaaS: manage apps, databases and domains on your own servers as code.

[Docs](https://docs.levelrail.com) &middot; [GitHub](https://github.com/glincker/levelrail) &middot; [Live demo](https://demo.levelrail.com) &middot; [Provider docs](https://docs.levelrail.com/terraform-provider) &middot; [Terraform registry](https://registry.terraform.io/providers/glincker/levelrail/latest) &middot; [OpenTofu registry](https://search.opentofu.org/provider/glincker/levelrail/latest)

## Quickstart

```hcl
terraform {
  required_providers {
    levelrail = { source = "glincker/levelrail" }
  }
}

provider "levelrail" {
  url   = "https://levelrail.example.com"
  token = var.api_token
}

variable "api_token" {
  type      = string
  sensitive = true
}
```

Then run `terraform init` or `tofu init`. `url` and `token` fall back to `APP_API_URL` and `APP_API_TOKEN`.

## About the code

A terraform-plugin-framework provider for the control plane REST API. It is a separate Go module so it never affects the main binary.

User documentation, the example and import IDs: [Terraform provider docs](https://docs.levelrail.com/terraform-provider).

## Layout

- `main.go`: provider server entry point.
- `internal/provider/brand.go`: the only file that names the product (resource prefix, registry address, env vars).
- `internal/provider/client.go`: JSON client and the wire types, checked by hand against the Go handlers because the OpenAPI document does not describe request bodies.
- `internal/provider/resource_*.go`, `datasources.go`: resources and data sources.

## Check

```bash
go build ./... && go vet ./... && go test ./...
```

Acceptance tests are skipped unless `TF_ACC=1`, `APP_API_URL` and `APP_API_TOKEN` are set. See the docs page for the dev mode control plane recipe.

## Adding a resource

Add a `resource_<name>.go`, register it in `provider.go`, build its type name from `req.ProviderTypeName`, and add it to `docs/terraform-provider.md` with its import ID.

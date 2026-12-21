#!/usr/bin/env bash
# Formats the examples and regenerates docs/ from the provider schema, using tofu or terraform.
set -euo pipefail

root="$(cd "$(dirname "$0")/.." && pwd)"
tf="${TF:-$(command -v tofu || command -v terraform)}"
work="$(mktemp -d)"
trap 'rm -rf "$work"' EXIT

"$tf" fmt -recursive "$root/examples"

(cd "$root" && go build -o "$work/terraform-provider-ringcentral" .)

cat > "$work/cli.tfrc" <<RC
provider_installation {
  dev_overrides {
    "registry.terraform.io/smith-system/ringcentral" = "$work"
    "registry.opentofu.org/smith-system/ringcentral" = "$work"
  }
  direct {}
}
RC

cat > "$work/main.tf" <<TF
terraform {
  required_providers {
    ringcentral = {
      source = "smith-system/ringcentral"
    }
  }
}
TF

TF_CLI_CONFIG_FILE="$work/cli.tfrc" "$tf" -chdir="$work" providers schema -json |
  jq '{format_version, provider_schemas: {"registry.terraform.io/hashicorp/ringcentral": (.provider_schemas | to_entries[0].value)}}' \
    > "$work/schema.json"

cd "$root/tools"
go run github.com/hashicorp/terraform-plugin-docs/cmd/tfplugindocs generate \
  --provider-dir "$root" \
  --provider-name ringcentral \
  --rendered-provider-name RingCentral \
  --providers-schema "$work/schema.json"

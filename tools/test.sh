#!/usr/bin/env bash
# Runs the test suite with whichever of tofu or terraform is given in TF or found on PATH.
set -euo pipefail

cd "$(dirname "$0")/.."
tf="${TF:-}"
if [ -z "$tf" ]; then
  tf="$(command -v tofu || command -v terraform)"
fi
tf="$(command -v "$tf")"

export TF_ACC_TERRAFORM_PATH="$tf"
if [ "$(basename "$tf")" = "tofu" ]; then
  export TF_ACC_PROVIDER_NAMESPACE=hashicorp
  export TF_ACC_PROVIDER_HOST=registry.opentofu.org
fi

go test -v -cover -timeout=300s -parallel=10 ./...

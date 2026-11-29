set shell := ["bash", "-c"]

default:
    @just --list

build:
    go build -o bin/api ./cmd/api
    chmod +x bin/api

    go build -o bin/cli ./cmd/cli
    chmod +x bin/cli

run-cli env *args:
    #!/usr/bin/env bash
    set -euo pipefail
    case "{{ env }}" in
        dev) cfg=dev ;;
        staging) cfg=stg ;;
        prod) cfg=prd ;;
        *) echo "unknown env: {{ env }}" >&2; exit 1 ;;
    esac
    doppler -c "$cfg" run -- go run ./cmd/cli {{ args }}

db-migration-create name:
    ./db/create-migration.sh {{ name }}

db-migration-apply env op:
    #!/usr/bin/env bash
    set -euo pipefail
    case "{{ env }}" in
        dev) cfg=dev ;;
        staging) cfg=stg ;;
        prod) cfg=prd ;;
        *) echo "unknown env: {{ env }}" >&2; exit 1 ;;
    esac
    doppler -c "$cfg" run -- ./db/apply-migration.sh {{ op }}

build-lambda:
    GOARCH=arm64 GOOS=linux go build -tags lambda.norpc -o ./bin/bootstrap ./cmd/lambda
    cd bin && zip lambda.zip ./bootstrap

tf-init state_bucket:
    cd infra && terraform init -backend-config="bucket={{ state_bucket }}"

tf-plan:
    cd infra && terraform plan -var="doppler_workspace_id=$(doppler settings --json | jq -r .id)" -var="doppler_secret_name=$(doppler -c prd secrets get AWS_DOPPLER_SECRET_NAME --plain)" -var="s3_bucket_name=$(doppler -c prd secrets get AWS_S3_BUCKET_NAME --plain)"

tf-apply: build-lambda
    cd infra && terraform apply -auto-approve -var="doppler_workspace_id=$(doppler settings --json | jq -r .id)" -var="doppler_secret_name=$(doppler -c prd secrets get AWS_DOPPLER_SECRET_NAME --plain)" -var="s3_bucket_name=$(doppler -c prd secrets get AWS_S3_BUCKET_NAME --plain)"
    doppler -c prd secrets set API_BASE_URL=$(cd infra && terraform output -raw lambda_function_url)

run-api env:
    #!/usr/bin/env bash
    set -euo pipefail
    case "{{ env }}" in
        dev) cfg=dev ;;
        staging) cfg=stg ;;
        prod) cfg=prd ;;
        *) echo "unknown env: {{ env }}" >&2; exit 1 ;;
    esac
    air --build.cmd "just build" --build.bin "doppler -c $cfg run -- ./bin/api"

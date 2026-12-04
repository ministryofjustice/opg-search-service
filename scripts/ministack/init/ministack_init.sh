#! /usr/bin/env bash

set -euo pipefail

awslocal opensearch create-domain --domain-name search-service

python - <<'PY'
import json
import time
import urllib.error
import urllib.request

import boto3

client = boto3.client(
    "opensearch",
    endpoint_url="http://localhost:4566",
    region_name="eu-west-1",
    aws_access_key_id="ministack",
    aws_secret_access_key="ministack",
)
deadline = time.monotonic() + 300
while True:
    domain = client.describe_domain(DomainName="search-service")["DomainStatus"]
    try:
        if domain["Processing"]:
            raise RuntimeError("OpenSearch domain is still provisioning")
        with urllib.request.urlopen(
            f"http://{domain['Endpoint']}/_cluster/health?wait_for_status=yellow&timeout=5s",
            timeout=10,
        ) as response:
            health = json.load(response)
        if health["timed_out"] or health["status"] not in ("yellow", "green"):
            raise RuntimeError(f"OpenSearch domain is not ready: {health}")
        break
    except (urllib.error.URLError, TimeoutError, RuntimeError) as error:
        if time.monotonic() >= deadline:
            raise RuntimeError("Timed out waiting for the Ministack OpenSearch domain") from error
        print(f"Waiting for OpenSearch: {error}", flush=True)
        time.sleep(2)
PY

# Set secrets in Secrets Manager
awslocal secretsmanager create-secret --name local/jwt-key \
   --description "JWT secret for Go services authentication" \
   --secret-string "MyTestSecret"

awslocal secretsmanager create-secret --name local/user-hash-salt \
   --description "Email salt for Go services authentication" \
   --secret-string "ufUvZWyqrCikO1HPcPfrz7qQ6ENV84p0"

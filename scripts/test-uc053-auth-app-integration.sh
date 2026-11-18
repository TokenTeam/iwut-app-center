#!/usr/bin/env bash
set -euo pipefail

source "$(dirname "${BASH_SOURCE[0]}")/integration-lib.sh"
integration_init
app_container_name="${container_name}-app"
uc053_cleanup() {
  local code=$?
  set +e
  if docker inspect "${app_container_name}" >/dev/null 2>&1; then
    timeout 10s docker logs "${app_container_name}" >"${integration_log_dir}/app-center.log" 2>&1
    timeout 15s docker rm -f "${app_container_name}" >/dev/null 2>&1
  fi
  (exit "${code}")
  integration_cleanup
}
trap uc053_cleanup EXIT

auth_image="${AUTH_CENTER_IMAGE:?set the final local Auth image}"
app_image="${APP_CENTER_LOCAL_IMAGE:?set the final local App image}"
expected_api="$(git rev-parse HEAD:api)"
[[ -n "${auth_image}" ]] || { echo "AUTH_CENTER_IMAGE must not be empty" >&2; exit 1; }
for tool in openssl base64 sha256sum; do command -v "${tool}" >/dev/null || { echo "Missing ${tool}" >&2; exit 1; }; done

# Reserve all five default listeners together, including controlled SMTP.
mapfile -t fixture_ports < <(python3 - <<'PORTS'
import socket
sockets = [socket.socket() for _ in range(5)]
for s in sockets: s.bind(('127.0.0.1', 0))
for s in sockets: print(s.getsockname()[1])
for s in sockets: s.close()
PORTS
)
auth_http_port="${UC033_AUTH_HTTP_PORT:-${fixture_ports[0]}}"
auth_grpc_port="${UC033_AUTH_GRPC_PORT:-${fixture_ports[1]}}"
app_http_port="${UC033_APP_HTTP_PORT:-${fixture_ports[2]}}"
app_grpc_port="${UC033_APP_GRPC_PORT:-${fixture_ports[3]}}"
for port in "${auth_http_port}" "${auth_grpc_port}" "${app_http_port}" "${app_grpc_port}" "${fixture_ports[4]}"; do
  validate_port "${port}"
done
python3 - "${auth_http_port}" "${auth_grpc_port}" "${app_http_port}" "${app_grpc_port}" "${fixture_ports[4]}" <<'PORTCHECK'
import sys
ports = list(map(int, sys.argv[1:]))
if len(set(ports)) != len(ports): raise SystemExit('Fixture ports must be distinct')
PORTCHECK
export AUTH_FIXTURE_SMTP_ADDR="127.0.0.1:${fixture_ports[4]}"
export AUTH_FIXTURE_SMTP_CERT_FILE="${temporary_dir}/smtp-cert.pem" AUTH_FIXTURE_SMTP_KEY_FILE="${temporary_dir}/smtp-key.pem"
openssl req -x509 -newkey rsa:2048 -nodes -days 1 -subj /CN=localhost \
  -addext 'subjectAltName=IP:127.0.0.1' -keyout "${AUTH_FIXTURE_SMTP_KEY_FILE}" \
  -out "${AUTH_FIXTURE_SMTP_CERT_FILE}" >/dev/null 2>&1
printf '%s' 'known-compromised-fixture-password' | sha256sum | cut -d ' ' -f 1 >"${temporary_dir}/password-blocklist.txt"
password_blocklist_sha="$(sha256sum "${temporary_dir}/password-blocklist.txt" | cut -d ' ' -f 1)"

app_image_id="$(docker image inspect --format '{{.Id}}' "${app_image}")"
for image in "${auth_image}" "${app_image}"; do
  wanted_api="${UC053_EXPECTED_AUTH_API:-${expected_api}}"
  if [[ "${image}" == "${app_image}" ]]; then wanted_api="${UC053_EXPECTED_APP_API:-${expected_api}}"; fi
  actual_api="$(docker image inspect --format '{{if index .Config.Labels "iwut.api.revision"}}{{index .Config.Labels "iwut.api.revision"}}{{else}}{{index .Config.Labels "io.iwut.api.revision"}}{{end}}' "${image}")"
  [[ "${actual_api}" == "${wanted_api}" ]] || { echo "Wrong or missing API revision label for ${image}" >&2; exit 1; }
done
printf '%s\n' "App image: ${app_image} (${app_image_id})"
auth_image_id="$(docker image inspect --format '{{.Id}}' "${auth_image}")"
echo "Auth Center image: ${auth_image} (${auth_image_id})"

generate_key() {
  local name="$1"
  openssl genpkey -algorithm RSA -pkeyopt rsa_keygen_bits:2048 -out "${temporary_dir}/${name}.pem" >/dev/null 2>&1
  openssl pkey -in "${temporary_dir}/${name}.pem" -pubout -out "${temporary_dir}/${name}.pub.pem"
}

generate_key app-service
generate_key auth-service
generate_key auth-identity
generate_key oidc
generate_key delegation
generate_key issuer-caller

app_private_key_b64="$(base64 -w0 < "${temporary_dir}/app-service.pem")"
app_public_key_b64="$(base64 -w0 < "${temporary_dir}/app-service.pub.pem")"
issuer_public_key_b64="$(base64 -w0 < "${temporary_dir}/issuer-caller.pub.pem")"
auth_public_key_b64="$(base64 -w0 < "${temporary_dir}/auth-service.pub.pem")"
auth_identity_private_key_b64="$(base64 -w0 < "${temporary_dir}/auth-identity.pem")"
association_encrypt_key="$(openssl rand -base64 32 | tr -d '\n')"
association_lookup_key="$(openssl rand -base64 32 | tr -d '\n')"

auth_callers_json="$(printf '{"iwut-app-center":{"status":"ACTIVE","keys":{"app-center-uc033":{"publicKeyPemB64":"%s"}},"permissions":["auth.scope-catalog.read","auth.developer-status.read","auth.system-principal.resolve","auth.script-scope-source.apply","auth.script-scope-source.read","auth.script-execution.issue"],"systemPrincipalPurposes":["app-center.review-auto-rejection"]},"gateway":{"status":"ACTIVE","keys":{"app-center-uc033":{"publicKeyPemB64":"%s"}},"permissions":["auth.identity.issue","auth.oauth.delegation.issue"],"identityAudiences":["iwut-app-center","iwut-auth-center"]}}' "${app_public_key_b64}" "${issuer_public_key_b64}")"
auth_callers_b64="$(printf '%s' "${auth_callers_json}" | base64 -w0)"
app_callers_json="$(printf '{"iwut-auth-center":{"status":"ACTIVE","keys":{"auth-service-uc033":{"publicKeyPemB64":"%s"}},"permissions":["app.oauth.client.read","app.oauth.client.verify","app.oauth.runtime.resolve","app.oauth.context.resolve","app.oauth.redirects.read"]}}' "${auth_public_key_b64}")"
app_callers_b64="$(printf '%s' "${app_callers_json}" | base64 -w0)"

python3 - "${temporary_dir}" "${app_grpc_port}" <<'PY'
import datetime
import hashlib
import json
import pathlib
import sys

root = pathlib.Path(sys.argv[1])
app_grpc_port = sys.argv[2]

def write(name, value):
    (root / name).write_text(json.dumps(value, separators=(",", ":")), encoding="utf-8")

write("profile-catalog.json", {"definitions": []})
write("oauth-scopes.json", [
    {"Name": "openid", "Label": "Login", "Description": "Identify account", "Kind": "PROTOCOL", "Audience": "", "Enabled": True},
    {"Name": "offline_access", "Label": "Background", "Description": "Refresh access", "Kind": "PROTOCOL", "Audience": "", "Enabled": True},
    {"Name": "items.read", "Label": "Items", "Description": "Read items", "Kind": "RESOURCE", "Audience": "resource-service", "Enabled": True},
])
route = {
    "routeId": "resource-read",
    "audience": "resource-service",
    "protocol": "HTTP",
    "method": "GET",
    "path": "/items/{id}",
    "requiredScopes": ["items.read"],
    "allowedChannels": ["STABLE"],
}
write("oauth-routes.json", {
    "version": 1,
    "routes": [route],
    "callers": {"gateway": {"routes": ["resource-read"], "audiences": ["resource-service"]}},
})
canonical = json.dumps({"version": 1, "routes": [route]}, separators=(",", ":")).encode()
(root / "route-policy-digest").write_text(hashlib.sha256(canonical).hexdigest(), encoding="ascii")
write("clock.json", {"observedAt": datetime.datetime.now(datetime.timezone.utc).isoformat().replace("+00:00", "Z"), "offsetMillis": 0})
oauth_config = {
    "clockObservationFile": "/run/iwut-uc033/clock.json",
    "resourceScopesReady": True,
    "issuer": "https://auth.example.test/oidc",
    "portalOrigin": "https://auth.example.test",
    "portalLoginURL": "https://auth.example.test/login",
    "sectorSuffix": "sectors.example.test",
    "catalogFile": "/run/iwut-uc033/oauth-scopes.json",
    "appTarget": "127.0.0.1:" + app_grpc_port,
    "appPlaintextLoopback": True,
    "serviceKeyFile": "/run/iwut-uc033/auth-service.pem",
    "serviceKeyId": "auth-service-uc033",
    "oidcKeyFile": "/run/iwut-uc033/oidc.pem",
    "oidcKeyId": "oidc-uc033",
    "delegationKeyFile": "/run/iwut-uc033/delegation.pem",
    "delegationKeyId": "delegation-uc033",
    "routePolicyFile": "/run/iwut-uc033/oauth-routes.json",
    "publicEnabled": True,
    "portalReady": True,
    "gatewayReady": True,
    "refreshEnabled": True,
}
write("oauth.json", oauth_config)
PY

# Keep fixture keys/private material under integration_init's umask 077;
# the Auth container runs as this user and only reads the mounted directory.
start_integration_mongo

export AUTH_CENTER_INTEGRATION_TARGET="127.0.0.1:${auth_grpc_port}"
export AUTH_CENTER_INTEGRATION_DATABASE="iwut_auth_center_uc053_e2e"
export UC053_APP_DATABASE="iwut_app_center_uc053_e2e"
export UC053_AUTH_CONTAINER="${auth_container_name}"
export UC053_IDENTITY_CALLER_KEY_FILE="${temporary_dir}/issuer-caller.pem"
export APP_CENTER_SERVICE_IDENTITY_ID="iwut-app-center"
export APP_CENTER_SERVICE_IDENTITY_KID="app-center-uc033"
export APP_CENTER_SERVICE_IDENTITY_PRIVATE_KEY_PEM_B64="${app_private_key_b64}"
export UC033_APP_SERVICE_CALLERS_B64="${app_callers_b64}"
export UC033_AUTH_HTTP_ADDR="127.0.0.1:${auth_http_port}"
export UC033_APP_HTTP_ADDR="127.0.0.1:${app_http_port}"
export UC033_APP_GRPC_ADDR="127.0.0.1:${app_grpc_port}"
export UC033_ROUTE_POLICY_DIGEST="$(<"${temporary_dir}/route-policy-digest")"
export UC033_AUTH_CLOCK_FILE="${temporary_dir}/clock.json"

docker run --detach --name "${auth_container_name}" \
  --network host --user "$(id -u):$(id -g)" \
  --mount "type=bind,src=${temporary_dir},dst=/run/iwut-uc033,readonly" \
  --env "AUTH_CENTER_HTTP_ADDR=127.0.0.1:${auth_http_port}" \
  --env "AUTH_CENTER_GRPC_ADDR=127.0.0.1:${auth_grpc_port}" \
  --env "AUTH_CENTER_MONGO_URI=${MONGODB_INTEGRATION_URI}" \
  --env "AUTH_CENTER_MONGO_DATABASE=${AUTH_CENTER_INTEGRATION_DATABASE}" \
  --env "AUTH_CENTER_SERVICE_CALLERS_B64=${auth_callers_b64}" \
  --env "AUTH_USER_ENDPOINTS_ENABLED=true" \
  --env "AUTH_IDENTITY_ISSUANCE_ENABLED=true" \
  --env "AUTH_AUTHENTICATION_SERVICE_ID=iwut-auth-center:test" \
  --env "AUTH_SESSION_TTL=24h" \
  --env "AUTH_ASSOC_KEY_VERSION=v1" \
  --env "AUTH_ASSOC_ENCRYPT_KEY=${association_encrypt_key}" \
  --env "AUTH_ASSOC_LOOKUP_KEY=${association_lookup_key}" \
  --env AUTH_EMAIL_BINDING_ENABLED=true --env "AUTH_EMAIL_BINDING_HMAC_KEY=$(openssl rand 32 | base64 -w0)" \
  --env "AUTH_SMTP_ADDR=${AUTH_FIXTURE_SMTP_ADDR}" --env AUTH_SMTP_FROM=auth@example.test --env AUTH_SMTP_TLS_MODE=implicit_tls \
  --env AUTH_SMTP_CA_FILE=/run/iwut-uc033/smtp-cert.pem --env AUTH_SMTP_TIMEOUT=10s \
  --env AUTH_PASSWORD_ENABLED=true --env "AUTH_PASSWORD_OPERATION_HMAC_KEY=$(openssl rand 32 | base64 -w0)" \
  --env AUTH_PASSWORD_BLOCKLIST_FILE=/run/iwut-uc033/password-blocklist.txt \
  --env AUTH_PASSWORD_BLOCKLIST_VERSION=app-uc033-e2e-v1 --env AUTH_PASSWORD_BLOCKLIST_SOURCE=app-controlled-e2e \
  --env "AUTH_PASSWORD_BLOCKLIST_SHA256=${password_blocklist_sha}" --env AUTH_PASSWORD_READINESS_CONFIRMED=true \
  --env "AUTH_PROFILE_CATALOG_FILE=/run/iwut-uc033/profile-catalog.json" \
  --env "AUTH_USER_IDENTITY_ISSUER=https://auth.e2e.test" \
  --env 'AUTH_USER_IDENTITY_PUBLIC_KEYS_JSON={"auth-identity-uc033":"/run/iwut-uc033/auth-identity.pub.pem"}' \
  --env "AUTH_USER_IDENTITY_SIGNING_KID=auth-identity-uc033" \
  --env "AUTH_USER_IDENTITY_PRIVATE_KEY_PEM_B64=${auth_identity_private_key_b64}" \
  --env AUTH_PLATFORM_ADMIN_ENDPOINTS_ENABLED=true --env AUTH_EMAIL_RECOVERY_READY=true --env AUTH_EMAIL_LOGIN_ENABLED=true \
  --env "AUTH_EMAIL_LOGIN_CODE_KEY=$(openssl rand 32 | base64 -w0)" \
  --env AUTH_SCOPE_MANAGEMENT_ENABLED=true --env AUTH_SCRIPT_PERMISSION_ENDPOINTS_ENABLED=true --env AUTH_SCRIPT_SCOPE_SOURCE_ENABLED=true --env AUTH_SCRIPT_EXECUTION_ENABLED=true \
  --env "AUTH_CENTER_OAUTH_CONFIG_FILE=/run/iwut-uc033/oauth.json" \
  "${auth_image_id}" >/dev/null

deadline=$((SECONDS + startup_timeout))
# Listener readiness is followed by a nonmutating real gRPC readiness probe
# in registerAuthFixture, before the App test starts its business requests.
while true; do
  running="$(docker inspect --format '{{.State.Running}}' "${auth_container_name}" 2>/dev/null || true)"
  [[ "${running}" == "true" ]] || { echo "Auth exited before readiness; see diagnostics" >&2; exit 1; }
  if python3 - "${auth_http_port}" "${auth_grpc_port}" <<'READY'
import socket
import sys

for raw in sys.argv[1:]:
    try:
        with socket.create_connection(("127.0.0.1", int(raw)), timeout=0.5):
            pass
    except OSError:
        sys.exit(1)
READY
  then break; fi
  (( SECONDS < deadline )) || { echo "Auth readiness timed out" >&2; exit 1; }
  sleep 0.2
done
[[ "$(docker inspect --format '{{.State.Running}}' "${auth_container_name}")" == true ]] || { echo "Auth exited during readiness" >&2; exit 1; }

app_db=(--env "APP_CENTER_MONGO_URI=${MONGODB_INTEGRATION_URI}" --env "APP_CENTER_MONGO_DATABASE=${UC053_APP_DATABASE}")
docker run --rm --network host "${app_db[@]}" "${app_image_id}" migrate >"${integration_log_dir}/app-migrate.log" 2>&1
docker run --detach --name "${app_container_name}" --network host --user "$(id -u):$(id -g)" \
  --add-host reviewable.e2e.edu:8.8.8.8 \
  --mount "type=bind,src=${temporary_dir},dst=/run/iwut-uc033,readonly" \
  "${app_db[@]}" \
  --env "APP_CENTER_HTTP_ADDR=${UC033_APP_HTTP_ADDR}" --env "APP_CENTER_GRPC_ADDR=${UC033_APP_GRPC_ADDR}" \
  --env APP_CENTER_IDENTITY_ISSUER=https://auth.e2e.test --env APP_CENTER_IDENTITY_AUDIENCE=iwut-app-center \
  --env APP_CENTER_IDENTITY_PUBLIC_KEYS=auth-identity-uc033=/run/iwut-uc033/auth-identity.pub.pem \
  --env "APP_CENTER_AUTH_SCOPE_CATALOG_GRPC_TARGET=${AUTH_CENTER_INTEGRATION_TARGET}" \
  --env APP_CENTER_SERVICE_IDENTITY_ID --env APP_CENTER_SERVICE_IDENTITY_KID --env APP_CENTER_SERVICE_IDENTITY_PRIVATE_KEY_PEM_B64 \
  --env "APP_CENTER_SERVICE_CALLERS_B64=${app_callers_b64}" \
  --env APP_CENTER_SCRIPT_EXECUTION_ISSUER=https://auth.example.test/oidc --env APP_CENTER_SCRIPT_EXECUTION_KID=delegation-uc033 \
  --env APP_CENTER_SCRIPT_EXECUTION_PUBLIC_KEY_FILE=/run/iwut-uc033/delegation.pub.pem \
  "${app_image_id}" >/dev/null
{
  for container in "${auth_container_name}" "${app_container_name}"; do
    docker inspect "${container}" --format '{{.Name}} {{.Image}}'
  done
} | tee "${integration_log_dir}/container-image-ids.txt"
[[ "$(docker inspect "${auth_container_name}" --format '{{.Image}}')" == "${auth_image_id}" ]]
[[ "$(docker inspect "${app_container_name}" --format '{{.Image}}')" == "${app_image_id}" ]]
deadline=$((SECONDS + startup_timeout))
while ! curl --fail --silent "http://${UC033_APP_HTTP_ADDR}/readyz" >/dev/null; do
  [[ "$(docker inspect --format '{{.State.Running}}' "${app_container_name}")" == true ]] || exit 1
  (( SECONDS < deadline )) || { echo "App readiness timed out" >&2; exit 1; }
  sleep 0.2
done

cd "${app_dir}"
go test -v -count=1 -race -timeout=6m -run '^TestE2E_UCAPP053_RealAuthScriptExecution$' ./cmd/app-center

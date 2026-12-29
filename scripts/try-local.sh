#!/usr/bin/env bash
# Try Axiom without installing anything: starts an agent on 127.0.0.1 as the
# current user with a throwaway CA, calls it, and shows what it answers and
# records. Everything lives in a temporary directory that is removed at the end.
#
#   bash scripts/try-local.sh          # run the tour and exit
#   bash scripts/try-local.sh --keep   # leave the agent running until Ctrl-C
#
# Needs openssl, curl and either Go or AXIOM_BIN=/path/to/axiom. Linux only (WSL
# works): on Windows, Axiom refuses files that are not owned by Administrators,
# so there is no version of this that runs without elevation.
#
# Not a deployment: the CA key is thrown away, and the configuration sets
# allow_service_owned_files, which a real installation must not.
set -euo pipefail

KEEP=0
case "${1:-}" in
  "") ;;
  --keep) KEEP=1 ;;
  *) echo "usage: try-local.sh [--keep]" >&2; exit 2 ;;
esac

PORT="${PORT:-18443}"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
[[ "$(uname -s)" == Linux ]] || { echo "error: this script needs Linux (WSL works)" >&2; exit 1; }
for tool in openssl curl; do
  command -v "$tool" >/dev/null || { echo "error: $tool is not installed" >&2; exit 1; }
done

work="$(mktemp -d)"
agent=""
cleanup() {
  [[ -n "$agent" ]] && kill "$agent" 2>/dev/null && wait "$agent" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT
trap 'exit 130' INT TERM

if [[ -n "${AXIOM_BIN:-}" ]]; then
  cp "$AXIOM_BIN" "$work/axiom"
elif command -v go >/dev/null; then
  echo "building axiom..."
  (cd "$repo_root" && CGO_ENABLED=0 go build -o "$work/axiom" ./cmd/axiom)
else
  echo "error: install Go, or set AXIOM_BIN to a release binary" >&2
  exit 1
fi
chmod 0755 "$work/axiom"

cd "$work"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 1 -subj "/CN=throwaway-ca" \
  -addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign" \
  -keyout ca.key -out ca.crt 2>/dev/null
issue() { # file common-name extended-key-usage
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj "/CN=$2" -keyout "$1.key" -out "$1.csr" 2>/dev/null
  printf 'subjectAltName=IP:127.0.0.1\nextendedKeyUsage=%s\n' "$3" > "$1.ext"
  openssl x509 -req -in "$1.csr" -CA ca.crt -CAkey ca.key -CAcreateserial -days 1 -extfile "$1.ext" -out "$1.crt" 2>/dev/null
}
issue server axiom-server serverAuth
issue client example-ci clientAuth

install -m 0750 "$repo_root/scripts/examples/hello-world.sh.sample" hello-world.sh
cat > config.yaml <<YAML
agent:
  id: try-local
  name: Local trial
  listen: { address: 127.0.0.1, port: $PORT }
security:
  allow_service_owned_files: true
  mtls:
    ca_file: $work/ca.crt
    cert_file: $work/server.crt
    key_file: $work/server.key
audit:
  path: $work/audit.log
actions:
  hello.world:
    command: $work/hello-world.sh
    timeout: 30s
authorization:
  identities:
    example-ci:
      actions: [hello.world]
YAML
chmod 0640 config.yaml ./*.key

./axiom -config "$work/config.yaml" > agent.log 2>&1 &
agent=$!
url="https://127.0.0.1:$PORT"
call() { curl -sS --max-time 10 --cacert ca.crt --cert client.crt --key client.key "$@"; }
for _ in $(seq 1 50); do
  call "$url/health" >/dev/null 2>&1 && break
  kill -0 "$agent" 2>/dev/null || { echo "error: the agent did not start:" >&2; cat agent.log >&2; exit 1; }
  sleep 0.1
done

echo
echo "1. Trigger an allowed action. The answer is a job ID, at once:"
reply="$(call -X POST "$url/v1/actions/hello.world")"
echo "   $reply"
job="$(sed -n 's/.*"job_id":"\([^"]*\)".*/\1/p' <<<"$reply")"
[[ -n "$job" ]] || { echo "error: no job was started" >&2; exit 1; }

echo "2. Ask for its result:"
for _ in $(seq 1 50); do
  status="$(call "$url/v1/jobs/$job")"
  [[ "$status" == *'"status":"queued"'* || "$status" == *'"status":"running"'* ]] || break
  sleep 0.1
done
echo "   $status"
echo "   $(call "$url/v1/jobs/$job/logs")"
[[ "$status" == *'"status":"succeeded"'* ]] || { echo "error: the job did not succeed" >&2; exit 1; }

echo "3. The same certificate asks for an action it is not allowed:"
echo "   HTTP $(call -o denied -w '%{http_code}' -X POST "$url/v1/actions/restart.database") $(cat denied)"

echo "4. A client without a certificate does not get past the TLS handshake:"
if curl -sS --max-time 10 --cacert ca.crt "$url/health" >/dev/null 2>refused; then
  echo "error: a client without a certificate was served" >&2; exit 1
fi
echo "   $(head -n 1 refused)"

echo "5. What the audit log recorded:"
sed 's/^/   /' audit.log

if [[ "$KEEP" == 1 ]]; then
  echo
  echo "The agent is still running. In another terminal:"
  echo "   cd $work"
  echo "   curl --cacert ca.crt --cert client.crt --key client.key -X POST $url/v1/actions/hello.world"
  echo "Its configuration is config.yaml in that directory. Press Ctrl-C to stop it and delete everything."
  wait "$agent"
fi

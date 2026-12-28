#!/usr/bin/env bash
# Runs integrations/jenkins in a real Jenkins controller (container) against a
# real Axiom agent on this host: loading the library from git with a library
# path, credentials binding, the CPS transformation, and the outcome of the
# build. Needs Docker, Go, git and openssl; everything it creates is temporary.
#
#   bash scripts/ci-jenkins-library.sh
set -euo pipefail

JENKINS_IMAGE="${JENKINS_IMAGE:-jenkins/jenkins:lts-jdk21}"
PLUGINS="workflow-job workflow-cps workflow-basic-steps workflow-durable-task-step pipeline-groovy-lib credentials-binding plain-credentials git"
PORT=18443

# Prints a failure, and on GitHub Actions also shows it on the run's page.
fail() { # title, file with details
  echo "FAIL: $1"
  cat "$2"
  if [[ "${GITHUB_ACTIONS:-}" == "true" ]]; then
    printf '::error title=%s::%s\n' "$1" "$(tail -c 6000 "$2" | sed -e 's/%/%25/g' -e 's/\r//g' | awk '{printf "%s%%0A", $0}')"
  fi
  exit 1
}

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
work="$(mktemp -d)"
agent_pid=""
cleanup() {
  docker rm -f axiom-ci-jenkins >/dev/null 2>&1 || true
  [[ -n "$agent_pid" ]] && kill "$agent_pid" 2>/dev/null || true
  rm -rf "$work"
}
trap cleanup EXIT

echo "== agent"
(cd "$repo_root" && CGO_ENABLED=0 go build -o "$work/axiom" ./cmd/axiom)
mkdir "$work/agent" "$work/jenkins" "$work/jenkins/certs" "$work/jenkins/out"
cd "$work/agent"
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -days 2 -subj "/CN=ci-ca" \
  -addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign" -keyout ca.key -out ca.crt 2>/dev/null
issue() { # name cn eku
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes -subj "/CN=$2" -keyout "$1.key" -out "$1.csr" 2>/dev/null
  printf 'subjectAltName=IP:127.0.0.1\nextendedKeyUsage=%s\nkeyUsage=digitalSignature\n' "$3" > "$1.ext"
  openssl x509 -req -in "$1.csr" -CA ca.crt -CAkey ca.key -CAcreateserial -days 2 -extfile "$1.ext" -out "$1.crt" 2>/dev/null
}
issue server axiom-server serverAuth
issue client example-ci clientAuth
script() { printf '#!/bin/sh\n%s\n' "$2" > "$1.sh"; chmod 0750 "$1.sh"; }
script ok    'echo output-of-ok'
script fail  'echo why-it-failed >&2; exit 7'
script echo  'printf "[%s]\n" "$AXIOM_PARAM_VALUE"'
script count "echo run >> $work/agent/runs"
{
  cat <<YAML
agent:
  id: ci-agent
  name: CI agent
  listen: { address: 127.0.0.1, port: $PORT }
security:
  allow_service_owned_files: true
  mtls:
    ca_file: $work/agent/ca.crt
    cert_file: $work/agent/server.crt
    key_file: $work/agent/server.key
audit:
  path: $work/agent/audit.log
authorization:
  identities:
    example-ci:
      actions: [ok, fail, count, echo]
actions:
YAML
  for a in ok fail count echo; do
    printf '  %s:\n    command: %s/%s.sh\n    timeout: 30s\n' "$a" "$work/agent" "$a"
  done
  printf '    parameters:\n      value: { type: string, pattern: ".+", required: true }\n'
} > config.yaml
chmod 0640 config.yaml server.key
"$work/axiom" -config "$work/agent/config.yaml" > agent.log 2>&1 &
agent_pid=$!
for _ in $(seq 1 50); do
  curl -sf --cacert ca.crt --cert client.crt --key client.key "https://127.0.0.1:$PORT/health" >/dev/null && break
  kill -0 "$agent_pid" 2>/dev/null || { cat agent.log; exit 1; }
  sleep 0.2
done

echo "== Jenkins ($JENKINS_IMAGE)"
cp ca.crt client.crt client.key "$work/jenkins/certs/"
cp "$repo_root/scripts/ci-jenkins-library.groovy" "$work/jenkins/run.groovy"
cp -r "$repo_root/integrations" "$work/jenkins/integrations"
# The container's jenkins user has another uid; these are throwaway keys.
chmod -R a+rX "$work" "$work/jenkins"
chmod 0777 "$work/jenkins/out"
docker run --name axiom-ci-jenkins --network host \
  -v "$work/jenkins":/work \
  -e AXIOM_URL="https://127.0.0.1:$PORT" \
  -e JAVA_OPTS="-Djenkins.install.runSetupWizard=false -Dhudson.plugins.git.GitSCM.ALLOW_LOCAL_CHECKOUT=true" \
  --entrypoint bash "$JENKINS_IMAGE" -ec '
    git init -q -b main /tmp/library
    cp -r /work/integrations /tmp/library/
    git -C /tmp/library add -A
    git -C /tmp/library -c user.name=ci -c user.email=ci@example.invalid commit -qm library
    mkdir -p "$JENKINS_HOME/init.groovy.d"
    cp /work/run.groovy "$JENKINS_HOME/init.groovy.d/"
    jenkins-plugin-cli --plugins '"$PLUGINS"' >/tmp/plugins.log 2>&1 || { cat /tmp/plugins.log; exit 1; }
    exec timeout 300 /usr/local/bin/jenkins.sh --httpPort=18080
  ' > "$work/jenkins.log" 2>&1 || true

if [[ ! -f "$work/jenkins/out/result" ]]; then
  fail "Jenkins did not finish the builds" "$work/jenkins.log"
fi
tail -1 "$work/jenkins/out/result" | grep -qx "ALL PASSED" || fail "Jenkins library" "$work/jenkins/out/result"
cat "$work/jenkins/out/result"
runs="$(wc -l < "$work/agent/runs")"
if [[ "$runs" != 2 ]]; then
  echo "FAIL: the counted action ran $runs times, want 2 (two calls with one key, then one without)"
  exit 1
fi
echo "ok   an idempotency key reused by a second call did not run the action again"

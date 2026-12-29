#!/usr/bin/env bash
# Runs the commands of docs/getting-started.md exactly as they are written, on
# Rocky Linux 9 with systemd as PID 1, so the guide cannot go stale unnoticed.
# Only the first block (download and install a published release) is replaced, by
# installing the RPM under test. Afterwards it checks the installed service.
#
#   bash scripts/ci-getting-started.sh /path/to/candidate.rpm
set -euo pipefail

IMAGE="rockylinux/rockylinux:9-ubi-init"

if [[ "${1:-}" != "--inside" ]]; then
  candidate="${1:?usage: ci-getting-started.sh /path/to/candidate.rpm}"
  repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
  work="$(mktemp -d)"
  trap 'docker rm -f axiom-ci-guide >/dev/null 2>&1 || true; rm -rf "$work"' EXIT
  cp "$candidate" "$work/candidate.rpm"
  # One file per ```bash block.
  awk -v dir="$work" '
    /^```bash$/ { n++; inside = 1; next }
    /^```$/     { inside = 0; next }
    inside      { print > sprintf("%s/block-%02d.sh", dir, n) }
  ' "$repo_root/docs/getting-started.md"
  cp "${BASH_SOURCE[0]}" "$work/guide.sh"
  docker run -d --name axiom-ci-guide --privileged --cgroupns=host --tmpfs /run --tmpfs /tmp \
    -v /sys/fs/cgroup:/sys/fs/cgroup:rw -v "$work":/work:ro "$IMAGE" /usr/sbin/init >/dev/null
  for _ in $(seq 1 60); do
    state="$(docker exec axiom-ci-guide systemctl is-system-running 2>/dev/null || true)"
    [[ "$state" == running || "$state" == degraded ]] && break
    sleep 1
  done
  status=0
  docker exec axiom-ci-guide bash /work/guide.sh --inside > "$work/output" 2>&1 || status=$?
  cat "$work/output"
  # On GitHub Actions, also show a failure on the run's page.
  if [[ "$status" -ne 0 && "${GITHUB_ACTIONS:-}" == "true" ]]; then
    printf '::error title=getting-started.md, systemd %s::%s\n' "$state" \
      "$(tail -c 2800 "$work/output" | sed -e 's/%/%25/g' -e 's/\r//g' | awk '{printf "%s%%0A", $0}')"
  fi
  exit "$status"
fi

# ------------------------------------------------------------------ inside
grep -q 'dnf install' /work/block-01.sh || { echo "FAIL: the first block is no longer the install step"; exit 1; }
# The image has curl-minimal, which conflicts with curl.
dnf -y -q install sudo openssl procps-ng /work/candidate.rpm >/dev/null
mkdir /root/guide && cd /root/guide

echo "== the guide, block by block"
{
  echo 'set -euo pipefail'
  for block in /work/block-*.sh; do
    [[ "$block" == */block-01.sh ]] && continue
    echo "echo '--- ${block##*/}'"
    cat "$block"
  done
} > all.sh
if ! bash all.sh > guide.out 2>&1; then
  cat guide.out
  journalctl -u axiom -n 30 --no-pager
  echo "FAIL: a command from the guide failed"
  exit 1
fi
cat guide.out

fails=0
check() { # description, command...
  local what="$1"; shift
  if "$@" >/dev/null 2>&1; then echo "  ok:   $what"; else echo "  FAIL: $what"; fails=$((fails + 1)); fi
}
call() { curl -sS --cacert ca.crt --cert client.crt --key client.key "$@"; }
trigger() { call -X POST https://localhost:8443/v1/actions/hello.world | grep -q '"job_id"'; }

echo "== what the guide promises"
check "the job succeeded"            grep -q '"status":"succeeded"' guide.out
check "its output came back"         grep -q 'Hello from Axiom!' guide.out
check "the audit log recorded it"    grep -q '"event":"finished"' guide.out

echo "== the installed service"
pid() { systemctl show -p MainPID --value axiom; }
check "runs as the axiom account"    test "$(ps -o user= -p "$(pid)")" = axiom
check "audit records reach journald" bash -c "journalctl -t axiom-audit --no-pager | grep -q finished"
before="$(pid)"
systemctl reload axiom; sleep 1
check "reload is applied"            grep -q '"event":"reloaded"' /var/log/axiom/audit.log
check "reload keeps the process"     test "$(pid)" = "$before"
kill -9 "$(pid)"; sleep 8
check "restarts after a crash"       systemctl is-active axiom
check "works after the restart"      trigger
systemctl stop axiom
check "stops cleanly"                test "$(systemctl show -p Result --value axiom)" = success
if [[ "$fails" -gt 0 ]]; then
  journalctl -u axiom -n 40 --no-pager
  echo "$fails FAILED"
  exit 1
fi
echo "ALL PASSED"

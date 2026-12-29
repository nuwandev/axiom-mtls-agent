# Getting started

From nothing installed to one action triggered, on a RHEL-family Linux host with
systemd (RHEL, Rocky Linux, AlmaLinux, CentOS Stream).

- **Just looking?** `bash scripts/try-local.sh` in a checkout starts a throwaway
  agent as your own user and shows what it does. Nothing is installed.
- **Windows?** See [`INSTALL-WINDOWS.md`](INSTALL-WINDOWS.md).
- **Ubuntu, Debian, or no package manager?** Install as in
  [`INSTALL.md` §4b](INSTALL.md#4b-from-a-downloaded-binary-no-package-manager-no-repository-checkout),
  then continue here at step 2.

CI runs the commands on this page as they are written, on Rocky Linux 9 under
systemd.

## 1. Install

Set `VERSION` to the newest release on the
[Releases](https://github.com/nuwandev/axiom-mtls-agent/releases) page, without
the leading `v`:

```bash
VERSION=X.Y.Z
RPM="axiom-${VERSION}-1.$(uname -m).rpm"
curl -fLO "https://github.com/nuwandev/axiom-mtls-agent/releases/download/v${VERSION}/${RPM}"
curl -fLO "https://github.com/nuwandev/axiom-mtls-agent/releases/download/v${VERSION}/SHA256SUMS"
sha256sum -c SHA256SUMS --ignore-missing
sudo dnf install -y "./${RPM}"
```

This creates the `axiom` service account, the directories, the systemd unit and a
`hello.world` action. It does not create certificates or a configuration, and it
does not start the service.

## 2. Certificates

Axiom needs three files: your CA certificate, and a certificate and key for this
server. Each client needs its own certificate from the same CA, and its Common
Name is the identity that Axiom authorizes. Axiom never issues certificates; use
your organization's CA (see [`certificates.md`](certificates.md)).

**To try it without a CA**, create a throwaway one. Do not use it for anything
else: its key sits unprotected in the current directory.

```bash
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
  -days 30 -subj "/CN=throwaway-ca" \
  -addext "basicConstraints=critical,CA:TRUE" -addext "keyUsage=critical,keyCertSign" \
  -keyout ca.key -out ca.crt

issue() { # file, common name, key usage, host name
  openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 -nodes \
    -subj "/CN=$2" -keyout "$1.key" -out "$1.csr"
  printf 'extendedKeyUsage=%s\nsubjectAltName=DNS:%s\n' "$3" "$4" > "$1.ext"
  openssl x509 -req -in "$1.csr" -CA ca.crt -CAkey ca.key -CAcreateserial -days 30 \
    -extfile "$1.ext" -out "$1.crt"
}
issue server axiom-server serverAuth localhost
issue client example-ci clientAuth example-ci
```

Put the server's three files in place. The service account may read them but not
change them, and Axiom refuses to start if it could:

```bash
sudo install -o root -g axiom -m 0640 ca.crt server.crt server.key /etc/axiom/certs/
```

## 3. Configuration

The example configuration allows the client `example-ci` to run `hello.world`:

```bash
sudo install -o root -g axiom -m 0640 /usr/share/doc/axiom/example.yaml /etc/axiom/config.yaml
```

If your client certificate has another Common Name, change `example-ci` under
`authorization.identities` to match it.

## 4. Start

```bash
sudo systemctl enable --now axiom
sleep 2
systemctl status axiom --no-pager
```

The pause matters: systemd reports the service as started before Axiom has checked
its files and opened the port, so an immediate `status` can look fine even when the
configuration is wrong.

If it does not start, `sudo journalctl -u axiom -n 20` names the exact file or
setting that is wrong.

## 5. Trigger an action

```bash
axiom_call() { curl -sS --cacert ca.crt --cert client.crt --key client.key "$@"; }

axiom_call https://localhost:8443/health
# {"status":"ok","agent":"example-uat-01","version":"..."}

axiom_call -X POST https://localhost:8443/v1/actions/hello.world | tee job.json
# {"job_id":"01J...","status":"queued"}
```

The action runs in the background. Ask for its result and its output by job ID:

```bash
JOB=$(sed -E 's/.*"job_id":"([^"]+)".*/\1/' job.json)
sleep 1
axiom_call "https://localhost:8443/v1/jobs/$JOB"
# {"job_id":"01J...","action":"hello.world","status":"succeeded","exit_code":0,...}
axiom_call "https://localhost:8443/v1/jobs/$JOB/logs"
# {"stdout":"Hello from Axiom!\n...","stderr":"",...}
```

Every step was recorded:

```bash
sudo tail -n 3 /var/log/axiom/audit.log
```

## Next

1. Write your own action: a script in `/opt/axiom/actions/`, owned `root:axiom`
   with mode `0750`, and an entry under `actions` ([`actions.md`](actions.md)).
   Changing actions needs `sudo systemctl restart axiom`.
2. Set `audit.max_bytes` so that the audit file cannot fill the disk
   ([`configuration.md`](configuration.md#audit-log)).
3. Call it from your pipeline ([`jenkins-integration.md`](jenkins-integration.md)).
4. Before production, replace the throwaway certificates and read
   [`INSTALL.md`](INSTALL.md) and [`security.md`](security.md).

# Axiom mTLS Agent: Server Automation Over Mutual TLS, an SSH Alternative for CI/CD

[![CI](https://github.com/nuwandev/axiom-mtls-agent/actions/workflows/ci.yml/badge.svg)](https://github.com/nuwandev/axiom-mtls-agent/actions/workflows/ci.yml)
[![Release](https://img.shields.io/github/v/release/nuwandev/axiom-mtls-agent)](https://github.com/nuwandev/axiom-mtls-agent/releases/latest)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

Axiom is a small agent you install on a server so that your CI/CD system can run
**a few scripts you chose**, and nothing else. The pipeline calls an HTTPS API with
a client certificate; it never gets a shell. One static binary, Linux and Windows.

```bash
curl --cacert ca.crt --cert client.crt --key client.key \
  -X POST https://server:8443/v1/actions/your.deploy \
  -d '{"parameters":{"image_tag":"v1.4.2"}}' -H 'Content-Type: application/json'
# {"job_id":"06HC0MRPQRSW52Z0EH5ENVF9PW","status":"queued"}
```

## The problem

A CI system often gets an SSH key to production so that it can run a deploy script.
That key can also do everything else the account can do, and so can anyone who steals it.

With Axiom, the credential can only start actions that the server's own
configuration lists for it. A client chooses *which* action, never *what* runs.

SSH can do part of this with a forced command, and for one or two fixed scripts that
is the simpler choice. See
[Axiom or an SSH forced command?](docs/ssh-comparison.md) for where each one fits.

## Try it

On Linux or WSL, with Go, OpenSSL and curl. It installs nothing: a throwaway agent
runs as your own user in a temporary directory.

```bash
git clone https://github.com/nuwandev/axiom-mtls-agent.git
cd axiom-mtls-agent
bash scripts/try-local.sh
```

It triggers an action, reads the result, tries an action the client is not allowed,
connects without a certificate, and prints the audit log (shortened here):

```text
1. Trigger an allowed action. The answer is a job ID, at once:
   {"job_id":"06HC0MRPQRSW52Z0EH5ENVF9PW","status":"queued"}
2. Ask for its result:
   {"job_id":"06HC0MRP...","action":"hello.world","status":"succeeded","exit_code":0,...}
3. The same certificate asks for an action it is not allowed:
   HTTP 403 {"error":"action not permitted for this identity"}
4. A client without a certificate does not get past the TLS handshake:
   curl: (56) ... tlsv13 alert certificate required
```

## Install

| | |
|---|---|
| **RHEL, Rocky, AlmaLinux, CentOS Stream** | RPM. [Getting started](docs/getting-started.md) goes from nothing to a triggered action |
| **Other Linux with systemd** | Binary and install script: [`INSTALL.md` §4b](docs/INSTALL.md#4b-from-a-downloaded-binary-no-package-manager-no-repository-checkout) |
| **Windows Server, Windows 10/11 Pro** | MSI, or zip with a readable script: [`INSTALL-WINDOWS.md`](docs/INSTALL-WINDOWS.md) |

Downloads are on the [Releases](https://github.com/nuwandev/axiom-mtls-agent/releases)
page, with [signed checksums](docs/verifying-downloads.md). The server needs no Go,
Git or checkout of this repository.

## How it works

```text
   CI/CD system
        │  HTTPS, client certificate required
        ▼
   Axiom agent    1. who is this?            certificate, verified against your CA
        │         2. may they run this?      identity -> allowed actions, else 403
        │         3. is the input valid?     each parameter against its pattern
        │         4. record it, or refuse    audit log, before anything runs
        ▼
   your script    run directly, no shell, with a timeout
```

Triggering returns a job ID at once and the script runs in the background. The client
polls for the result, so a dropped connection does not lose a deploy.

### Configuration

One YAML file names the actions and who may run them:

```yaml
agent:
  id: example-uat-01
  name: Example UAT Agent
  listen: { address: 0.0.0.0, port: 8443 }

security:
  mtls:
    ca_file: /etc/axiom/certs/ca.crt
    cert_file: /etc/axiom/certs/server.crt
    key_file: /etc/axiom/certs/server.key

actions:
  hello.world:
    command: /opt/axiom/actions/hello-world.sh
    timeout: 30s
    concurrency: shared

  # Add your own actions below -- Axiom has no opinion on what they do.
  # your.action.name:
  #   command: /opt/axiom/actions/your-script.sh
  #   timeout: 10m
  #   concurrency: exclusive
  #   parameters:
  #     some_param:
  #       type: string
  #       pattern: '^[a-zA-Z0-9._-]{1,128}$'
  #       required: true

authorization:
  identities:
    example-ci:              # the client certificate's Common Name
      actions: [hello.world]
```

A parameter reaches the script as an environment variable, `AXIOM_PARAM_SOME_PARAM`,
never as part of a command line. See [`configuration.md`](docs/configuration.md) for
every setting and [`actions.md`](docs/actions.md) for writing scripts.

### Why predefined actions, not arbitrary commands

An API that runs whatever a client sends is a remote shell with extra steps. Axiom has
no endpoint that accepts a command, and there will not be one. The only things it can
execute are the script paths in its configuration, which only root (or an
Administrator) can change.

### What's the product vs. what's yours

| Piece | Owned by |
|---|---|
| The Axiom binary/release | This project |
| `config.yaml` (agent identity, action definitions, authorization) | You, per server |
| Action scripts (what `command:` actually points to) | You, per server |
| Certificates (server + CA + client) | Your organization's PKI — see [`docs/certificates.md`](docs/certificates.md); Axiom only loads and verifies, never issues |
| CI/CD integration (Jenkins or otherwise) | Your pipeline, calling the HTTP API or the [Jenkins shared library](docs/jenkins-integration.md#jenkins-shared-library) — see [`docs/jenkins-integration.md`](docs/jenkins-integration.md) |

## API reference

| Method | Path | Purpose |
|---|---|---|
| `POST` | `/v1/actions/{action}` | Trigger a configured action. Optional JSON body: `{"parameters": {...}}`. Returns `202` + `{job_id, status}`, or `400`/`403`/`404`/`409`/`422`/`429` on rejection (`429`: the agent-wide job limit or the identity's trigger rate limit is reached). Optional `Idempotency-Key` header: a retry with the same key returns the original job and starts nothing; `422` if the key was already used with different parameters. |
| `GET` | `/v1/jobs/{job_id}` | Job status/result. Visible only to the identity that triggered the job; `404` if unknown, owned by another identity, or the agent has since restarted (unless `jobs.state_path` keeps job status across restarts); `403` if the identity is no longer allowed the job's action. |
| `GET` | `/v1/jobs/{job_id}/logs` | Captured, size-bounded stdout/stderr. Same owner-only visibility as the job itself. `410` for a job from before a restart, whose output is never kept. |
| `GET` | `/health` | Agent health. Authenticated by default (a client certificate is required at the TLS handshake); anonymous access is an explicit opt-in per agent. |

That is the complete API. There is no endpoint that accepts an arbitrary
command, by design.

From Jenkins, use the [shared library](docs/jenkins-integration.md#jenkins-shared-library).

## Security at a glance

| Property | How it is enforced |
|---|---|
| **Mutual TLS, no tokens** | A client certificate signed by your CA is required during the TLS handshake (TLS 1.2+, forward-secret AEAD suites only), and the chain and `clientAuth` key usage are verified again on every request. Anonymous `/health` is off unless you enable it. |
| **Default-deny authorization** | Each certificate identity has an explicit list of allowed actions. Unlisted identity or action: rejected. |
| **Job isolation** | A job's status and output are readable only by the identity that triggered it; anyone else gets the same `404` as for an unknown id. |
| **No arbitrary execution** | Only actions declared in config can run. Scripts are executed directly (no shell) with a fixed minimal `PATH`; the agent's own environment is not inherited. |
| **Validated parameters** | Each parameter must declare a pattern, matched against the whole value, and arrives only as an `AXIOM_PARAM_*` environment variable. Body size, parameter count and value length are capped. |
| **Integrity of what runs** | At startup and at every reload the config, CA, optional CRL, server certificate and key, and every action script (and their parent directories) must be root-owned and not writable by others, with no symlinks; the private key must not be readable by other users. Otherwise the agent refuses to start, or the reload changes nothing. |
| **Bounded resources** | Per-action timeouts kill the script and the processes it started, and whatever it left in the background is killed when it exits (on Linux, except a process that moved itself to a new session with `setsid`); output is size-capped; `jobs.max_concurrent` caps running jobs and an optional per-identity trigger rate limit caps how often an identity may trigger (`429` beyond either); an optional `agent.listen.max_connections` caps open connections; runs of an exclusive action do not overlap. |
| **Audit that fails closed** | `accepted`, `started`, `finished` and `rejected` events (and `reloaded` / `reload_failed` for configuration reloads) are recorded (rejections optionally capped per identity, with a summary of the rest), secret-looking values are redacted, and an action does not run if its accept or start record cannot be written. Both platforms can also forward every record to the system log (journald/syslog on Linux, the Application event log on Windows) for a central collector. |
| **Contained process** | Dedicated unprivileged account in a systemd sandbox (no capabilities, `NoNewPrivileges`, read-only filesystem except its log and state directories). On Windows: `NT SERVICE\axiom` virtual account, NTFS ACL checks, Job Object containment. |
| **Small attack surface** | One static binary with two third-party modules (`yaml.v3`, `golang.org/x/sys`), four HTTP routes, no shell, no database, and no outbound network connections. |
| **Verifiable releases** | Built in GitHub Actions with commit-pinned actions and an exact Go toolchain, `govulncheck` and CodeQL code scanning (Linux and Windows code) in CI, GPG-signed `SHA256SUMS` and RPMs, SLSA build provenance, and a CycloneDX SBOM for the Linux and Windows binaries. The signing key is available only to the publish job, and a real release fails without it. See [`docs/verifying-downloads.md`](docs/verifying-downloads.md). |

Tests cover each of these, including the negative cases. The
[threat model](docs/THREAT-MODEL.md) says what an attacker in each position can and
cannot do, and what is left over. Report vulnerabilities as described in
[`SECURITY.md`](SECURITY.md), not in a public issue.

## Supported platforms

| Platform | Status |
|---|---|
| RHEL-family Linux with systemd | Supported. Tested on Rocky Linux 9, also with SELinux enforcing |
| Ubuntu, Debian | Works; tested less. On Ubuntu, [`audit.path` must be moved](docs/INSTALL.md#6-configuration) |
| Windows Server 2016 to 2025 | Supported. Tested on Windows Server 2022 |
| Windows 10 and 11 Pro | Supported. Tested on Windows 11 Pro |

[`platforms.md`](docs/platforms.md) lists what was tested, with which version, and the
known gaps: Windows binaries are not Authenticode-signed (SmartScreen warns), Docker
and Kubernetes actions are untested (a Podman deploy has been run), and so is
third-party antivirus.

The API and the configuration schema are stable within 2.x. Coming from 1.x, read the
breaking changes in the [`CHANGELOG`](CHANGELOG.md) and
[`INSTALL.md` §14](docs/INSTALL.md#14-rollback) first.

## Documentation

| | |
|---|---|
| Start | [Getting started](docs/getting-started.md), [Axiom or SSH?](docs/ssh-comparison.md) |
| Install and operate | [Linux](docs/INSTALL.md), [Windows](docs/INSTALL-WINDOWS.md), [certificates](docs/certificates.md), [audit forwarding](docs/audit-validation.md) |
| Configure and call | [Configuration](docs/configuration.md), [actions](docs/actions.md), [Jenkins and other CI](docs/jenkins-integration.md), [Postman](docs/postman-testing.md) |
| Security | [Overview](docs/security.md), [threat model](docs/THREAT-MODEL.md), [Windows](docs/windows-security.md), [verifying downloads](docs/verifying-downloads.md) |

The same pages are at <https://nuwandev.github.io/axiom-mtls-agent/>.

## Roadmap

- Broader Linux distribution validation (Ubuntu/Debian).
- An end-to-end run of Docker and Kubernetes actions under the installed service.

The project stays small on purpose; [`CONTRIBUTING.md`](CONTRIBUTING.md) lists what is
out of scope.

## Contributing

Questions, bug reports and pull requests are welcome. Reports from platforms marked
"tested less" are especially useful. See [`CONTRIBUTING.md`](CONTRIBUTING.md) and
[`development.md`](docs/development.md).

## Author and license

Created and maintained by [Theekshana Nuwan](https://github.com/nuwandev)
([@nuwandev](https://github.com/nuwandev)). [MIT](LICENSE) licensed.

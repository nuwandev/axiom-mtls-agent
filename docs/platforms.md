# Platforms and what has been tested

The binary is static (`CGO_ENABLED=0`), so it runs on more systems than it has
been tested on. This page keeps the two apart. Real-host runs are not repeated for
every release; each one names the version it covered.

| OS | Implementation support | Validated |
|---|---|---|
| RHEL-family Linux (RHEL, Rocky, Alma, CentOS Stream), systemd-managed | Yes: static binary, no distro-specific dependency beyond `systemd` | **Rocky Linux 9.8, SELinux enforcing**, v2.0.1: RPM install, upgrade from and rollback to v1.2.1, mTLS, job execution, concurrency limit, clean stop, uninstall (no SELinux denials; the service runs as `unconfined_service_t`, so containment comes from the systemd sandbox, not SELinux). Earlier releases were validated end to end on Rocky Linux 9 (see `THREAT-MODEL.md`) |
| Other systemd-based Linux (Ubuntu, Debian and derivatives) | Yes: same static binary and unit file layout; no RHEL-specific code path exists | Exercised on Debian 13 under systemd (v2.0.x RPM), and on Ubuntu 24.04 (WSL2) with `scripts/install.sh` and the shipped unit: start, `systemctl reload`, `Restart=on-failure` after `SIGKILL` with job state restored. Not part of the validated matrix. On Ubuntu `/var/log` is group-writable (`root:syslog 0775`), so the default `audit.path` is refused; set it to `/var/lib/axiom/audit.log` (see `INSTALL.md`) |
| Windows Server 2016 / 2019 / 2022 / 2025 | Yes — service account model (`NT SERVICE\*` virtual accounts), Job Objects, and `icacls`/`takeown.exe` are all available since Windows Server 2008 R2, well below this project's Go-toolchain floor of Windows Server 2016/Windows 10 (Go 1.21+ does not run on anything older); capability scripts always run under the Windows PowerShell 5.1 that ships by default on every supported release, independent of whether PowerShell 7 is also installed | **Windows Server 2022**, v1.2.0 development code: full end-to-end real-host pass (install → ACLs → service start → mTLS → SCM recovery → bad-config diagnostics → least-privilege → uninstall; see [`WINDOWS-SERVER-2022-VALIDATION.md`](WINDOWS-SERVER-2022-VALIDATION.md)) |
| Windows 10 / 11 Pro (any edition with Services + PowerShell) | Yes: nothing depends on the "Server" edition | **Windows 11 Pro**, v2.0.1 MSI: service install and ACLs, mTLS, job execution, upgrade from the v1.2.1 MSI, rollback, clean stop. v2.3.0 code, installed with `Install-Axiom.ps1`: `sc.exe control axiom paramchange` reload (identity added with the same process and a running job kept; a restart-only change refused), crash recovery by the service manager with `jobs.state_path` restoring job state, and reload events 105/106 in the Application log. Windows 10/11's default PowerShell execution policy is handled by invoking each capability script with `-ExecutionPolicy Bypass` for that one fixed, ACL-protected invocation; the host policy is never changed (see [`windows-security.md`](windows-security.md)) |
| Windows 7 / 8.1 / Server 2008 R2 / 2012 / 2012 R2 | **No** — the Go toolchain this project builds with (1.27) does not support running on these at all (Go dropped them in 1.21), independent of anything Axiom-specific | N/A |

Axiom runs as a native service on the host, not in a container. For installation
see [`INSTALL.md`](INSTALL.md) and [`INSTALL-WINDOWS.md`](INSTALL-WINDOWS.md).

## Checked on every change

CI installs the RPM on Rocky Linux 9 under systemd and follows
[`getting-started.md`](getting-started.md) command by command, then checks the
service account, `systemctl reload`, a restart after a crash, and a clean stop. It
also installs, upgrades and rolls back the RPM, and runs the test suite on Linux
and Windows. See [`development.md`](development.md) for what each test layer covers.

## Known gaps

- The Windows `.exe`/`.msi` are not Authenticode-signed, so SmartScreen
  warns on first run; RPMs and `SHA256SUMS` are GPG-signed and releases
  carry build provenance ([verification steps](verifying-downloads.md)).
- Audit forwarding is verified against journald on Linux. The Windows Event
  Log sink is covered by unit tests, an automated test against the real
  Event Log on a Windows runner, and a real service run on Windows 11 Pro, but
  has not yet been run on a Windows Server 2022 host. On either platform, point it at your collector and confirm with
  [`audit-validation.md`](audit-validation.md).
- A container deploy has been run end to end with rootless Podman 4.9 on Ubuntu
  24.04 (WSL2), with the agent started by hand and not by the installed systemd
  unit: start, replace, a real health check, and a missing image failing the job.
  Docker and Kubernetes actions have not been exercised, and third-party
  antivirus/EDR interoperability has not been tested.

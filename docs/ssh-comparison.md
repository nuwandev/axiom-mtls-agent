# Axiom or an SSH forced command?

SSH can already limit a key to one command. If that covers your case, use it:
it needs no new daemon. This page is for deciding which one fits.

## What SSH gives you

An `authorized_keys` entry can pin a key to a single program:

```text
restrict,command="/usr/local/bin/deploy.sh" ssh-ed25519 AAAA... ci-pipeline
```

`command=` ignores whatever the client asked to run (the script can read it from
`SSH_ORIGINAL_COMMAND`), and `restrict` turns off forwarding and terminal
allocation. This is a real boundary. An unrestricted deploy key, which is what
CI systems are often given, is not.

## Use a forced command when

- one or two pipelines run one or two scripts, and they rarely change;
- the scripts take no input from the client;
- you want the output streamed live to the build log;
- `sshd` is already reachable from CI and you would rather not open another port;
- you do not have a CA and do not want to run one.

## Where it starts to cost you

Each of these can be built around `sshd`. The question is whether you want to
write and maintain it.

| Need | Forced command | Axiom |
|---|---|---|
| Several actions per client | One key per action, or a wrapper script that parses `SSH_ORIGINAL_COMMAND` | A list of allowed actions per certificate identity |
| Input from the client | The wrapper parses and validates an arbitrary string | Declared parameters, each matched whole against a pattern, passed as environment variables |
| The connection drops during a deploy | Depends on the script; the client no longer learns the result | The job keeps running; the client polls it by ID |
| A retry must not deploy twice | Write it into the script | `Idempotency-Key` (kept across agent restarts with `jobs.state_path`) |
| Two deploys must not overlap | `flock` in the script | `concurrency: exclusive`, answered with `409` |
| A time limit that also stops what the script started | Write it into the script | `timeout` per action (on Linux, except a process that calls `setsid`) |
| Knowing who ran what, with which input and result | `sshd` logs the login; the rest is up to the script | One audit record each for accepted, started, finished and rejected; no record, no run |
| Script and key file permissions | `sshd` checks the key files, not the script | Scripts, config and certificates and every directory above them are checked at start and reload |
| Credentials that expire | SSH certificates, if you run an SSH CA | Client certificates from your CA |
| Windows hosts | OpenSSH Server with a PowerShell wrapper | The same config and API as on Linux |

## What Axiom costs instead

- Another service to install, patch and monitor, listening on its own port.
- A CA that issues server and client certificates. Axiom never issues them.
- Output is available when the job ends, not streamed, and is capped in size.
- It is a young project with one maintainer. `sshd` has decades of review behind
  it. Read the [threat model](THREAT-MODEL.md) before you rely on Axiom.

## What neither one changes

A client that is allowed to run a deploy can run that deploy. Both limit a stolen
credential to the actions you listed, not to good intentions, and both run the
script with the permissions of a local account. Give that account only what the
scripts need.

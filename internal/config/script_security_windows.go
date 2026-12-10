//go:build windows

package config

import "github.com/nuwandev/axiom/internal/winsec"

// checkScriptSecurity enforces, on Windows, that a configured action script
// is a real PowerShell file that no unauthorized local principal can modify
// or redirect: it must be a .ps1 file (not a reparse point, not a
// directory), its path must contain no shell-dangerous characters, it must
// be owned by Administrators / SYSTEM / TrustedInstaller, and its DACL must
// grant write/modify/delete/take-ownership to none of the other principals
// on the box — the Axiom service account included, so the agent can run its
// capabilities but never rewrite them.
func checkScriptSecurity(path string, _ bool) error {
	return winsec.ValidateCapabilityScript(path)
}

// requireSecureParentDir walks the directories above target and requires
// each to be trusted-owned, not a reparse point, with no untrusted write
// access, stopping at an ancestor whose DACL has inheritance disabled
// (SE_DACL_PROTECTED). That protected directory — normally
// %ProgramData%\Axiom, established by the installer — is the trust boundary;
// the walk deliberately does not climb to the volume root, because the
// default %ProgramData% ACL lets any user create files and would always fail.
// allowServiceOwned admits write access for the service account itself, as
// the unix check admits a service-owned directory: true for the audit log and
// job state directories, the dev opt-in otherwise.
func requireSecureParentDir(target string, allowServiceOwned bool) error {
	return winsec.RequireProtectedAncestry(target, allowServiceOwned)
}

// requireTrustedFile applies to the files Axiom trusts at startup (config,
// CA, server certificate, server key, CRL): not a reparse point, owned by a
// trusted principal, writable by no one else (the service account included),
// and for the private key readable by no one but them and the service.
func requireTrustedFile(path string, privateKey, _ bool) error {
	return winsec.ValidateTrustedFile(path, privateKey)
}

// rejectSymlink refuses a path whose final component is a reparse point
// (symbolic link or directory junction), matching the unix behaviour: a
// reparse point's real target is not covered by the ancestor-directory
// walk, so configured paths must be real files.
func rejectSymlink(path string) error {
	return winsec.RejectReparsePoint(path)
}

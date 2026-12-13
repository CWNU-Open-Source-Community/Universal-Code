# ADR 0214 · One product identity for Universal-Code

2026-12-13 · Accepted · Supersedes the naming decisions in ADRs 0064, 0106, 0124 and 0125

## Decision

Use Universal-Code in both locales. Executables, environment variables, MCP resources,
HTTP extension headers, browser preferences, packaging and developer tooling follow
the [identity table](../branding/compatibility-matrix.md). This is a breaking change.
Previous commands, environment-based runtime lookups and header aliases are retired.

## Data and authority

- Before opening the database or WebView, upgrade the selected Home. Validate SQLite
  and its journal, verify migrated credentials, and stop on ambiguous or unsafe input.
  A custom Home may be upgraded in place to retain Git-bound paths.
- Move each project configuration only on an explicit local command. Refuse a read
  that would silently discard existing restrictions or follow a link.
- Move the seven owned browser preferences at startup. A current setting wins.
  Failed writes leave the source available for retry.
- SQLite v242 updates saved routes for the built-in mock model, and accepts
  new mount paths and new skill formats. Previously applied
  SQL, recorded fingerprints, old skill content and signed manifest bytes stay
  reproducible. API views map stored skill formats to the current public name.
- Keep protocol retirement records, published checksums and original release URLs.
  Store signing still requires the actual publisher identity. Never infer permission
  to recover a sandbox from a renamed profile or grant a new session past authority.

## Evidence and rollback

Test a new installation, upgrades from v241, a busy or conflicting directory,
interrupted migration, browser storage failures, attachment headers, generated
clients, packaging and the full CI matrix. To roll back, stop all processes and
restore the previous binary, credentials and pre-upgrade data as a set. A database
already upgraded to v242 must not be opened for writes by the older application.

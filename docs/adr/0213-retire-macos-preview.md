# ADR 0213 · Retire the macOS desktop preview

2026-12-13 · Accepted · Supersedes [ADR 0097](0097-macos-desktop-portable-build.md)

## Decision

The team will focus desktop packaging and native acceptance on Windows. The
macOS preview lacked a supported signing, notarization and end-user acceptance
path. Its builds and platform-specific process supervision required separate
maintenance on both Intel and Apple Silicon.

Remove the macOS application, Keychain adapter, browser supervisor, archive
and disk image tools, release inputs and runner jobs. Keep the Windows signing,
attestation, artifact and download checks. Linux continues to exercise the CLI,
Go packages, web bundle and language servers. The desktop and workbench keep
their existing Surface tiers and Go-owned permission boundaries.

## Existing data and rollback

The six retired protocol identifiers cover process-local supervision,
platform-specific cleanup evidence, the Keychain service and release artifacts. No user database
conversion is required. Keep the retirement records, previous release files
and checksums. Do not erase credentials or user data on existing installations.

The last source revision with the preview is `074dfc18ff66dbeed27e85057353ac4ba70b1d1e`.
A future port must restore platform-specific process cleanup, credential
isolation, native acceptance tests and verifiable signed packages together.
Review the active protocol identifiers and platform matrix before enabling
desktop downloads again.

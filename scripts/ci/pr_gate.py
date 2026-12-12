#!/usr/bin/env python3
"""Require every CI job selected by the change classifier to succeed."""

from __future__ import annotations

import json
import os
import sys

from classify_changes import CHECKS


def _json_object(raw, name: str) -> dict:
    def unique_keys(pairs):
        obj = dict(pairs)
        if len(obj) != len(pairs):
            raise ValueError(f"{name} contains duplicate keys")
        return obj

    if not isinstance(raw, str):
        raise ValueError(f"{name} must be a JSON string")
    try:
        value = json.loads(raw, object_pairs_hook=unique_keys)
    except json.JSONDecodeError as exc:
        raise ValueError(f"invalid JSON in {name}: {exc}") from exc
    if not isinstance(value, dict):
        raise ValueError(f"{name} must contain an object")
    return value


def _selection(outputs) -> dict[str, bool]:
    if not isinstance(outputs, dict):
        raise ValueError("missing classify outputs")
    checks = _json_object(outputs.get("checks"), "classify.outputs.checks")
    invalid = checks.keys() ^ set(CHECKS)
    if invalid:
        raise ValueError("missing or unknown check flags: " + ", ".join(sorted(invalid)))
    for flag, enabled in checks.items():
        if not isinstance(enabled, bool):
            raise ValueError(f"check {flag} must be a boolean")
        if outputs.get(flag) != str(enabled).lower():
            raise ValueError(f"classify.outputs.{flag} is missing or disagrees with checks")
    if checks["full"] and not all(checks.values()):
        raise ValueError("full CI must select every check")
    return checks


def verify(needs: dict) -> None:
    classify = needs.get("classify")
    if not isinstance(classify, dict) or classify.get("result") != "success":
        raise ValueError("classify did not succeed")
    checks = _selection(classify.get("outputs"))
    required = {
        "go": True,  # Go control plane includes Store, race and dependency audit.
        "web": checks["web"],
        "web-build": checks["web"] or checks["journeys"],
        "web-audit": checks["web"],
        "code-intel-lsp": checks["lsp"],
        "rust": checks["rust"],
        "desktop-macos": checks["native"],
        "desktop": checks["native"],
        "ui-evidence-windows": checks["ui"],
        "full-ci": checks["full"],
    }
    unexpected = needs.keys() - required.keys() - {"classify"}
    if unexpected:
        raise ValueError("unknown dependencies: " + ", ".join(sorted(unexpected)))
    for name, selected in required.items():
        job = needs.get(name)
        result = job.get("result") if isinstance(job, dict) else None
        if result == "success" or (not selected and result == "skipped"):
            continue
        if result not in ("skipped", "failure", "cancelled"):
            raise ValueError(f"{name} has a missing or invalid result")
        raise ValueError(f"{name} reported {result}")


def main() -> int:
    try:
        verify(_json_object(os.environ.get("NEEDS_JSON"), "NEEDS_JSON"))
    except ValueError as exc:
        print(f"PR Gate failed: {exc}", file=sys.stderr)
        return 1
    print("All selected CI jobs succeeded")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())

from __future__ import annotations

import json
import os
import unittest
from contextlib import redirect_stderr, redirect_stdout
from io import StringIO
from unittest.mock import patch

from classify_changes import CHECKS, classify_paths
from pr_gate import main, verify


JOBS = ("web", "web-build", "web-audit", "code-intel-lsp", "rust",
        "desktop-macos", "desktop", "ui-evidence-windows", "full-ci")


def needs_for(checks, selected=()):
    outputs = {flag: str(value).lower() for flag, value in checks.items()}
    outputs["checks"] = json.dumps(checks)
    needs = {job: {"result": "success" if job in selected else "skipped"} for job in JOBS}
    needs["classify"] = {"result": "success", "outputs": outputs}
    needs["go"] = {"result": "success"}
    return needs


class PRGateTests(unittest.TestCase):
    def test_partial_runs_require_each_selected_job(self):
        for path, affected, selected in (
                (b"README.md", (), ()),
                (b"web/src/App.tsx", (), ("web", "web-build", "web-audit")),
                (b"cmd/workbenchjourney/main.go", (), ("web-build",)),
                (b"internal/codeintel/runtime.go", (), ("code-intel-lsp",)),
                (b"analyzers/src/lib.rs", (), ("rust", "desktop-macos", "desktop")),
                (b"cmd/cyberagent/main.go", (), ("desktop-macos", "desktop")),
                (b"internal/uievidence/run.go", ("project/internal/uievidence",), ("ui-evidence-windows",))):
            with self.subTest(path=path):
                needs = needs_for(classify_paths([path], affected), selected)
                verify(needs)
                for job in ("classify", "go", *selected):
                    needs[job]["result"] = "skipped"
                    with self.assertRaisesRegex(ValueError, job):
                        verify(needs)
                    needs[job]["result"] = "success"

    def test_web_alone_still_requires_build(self):
        checks = dict.fromkeys(CHECKS, False)
        checks["web"] = True
        with self.assertRaisesRegex(ValueError, "web-build"):
            verify(needs_for(checks, ("web", "web-audit")))

    def test_unselected_jobs_may_only_succeed_or_skip(self):
        needs = needs_for(classify_paths([b"README.md"]))
        needs["web"] = {"result": "success"}
        verify(needs)
        for record in (None, {}, {"result": "failure"}, {"result": "cancelled"}, {"result": "neutral"}):
            with self.subTest(record=record), self.assertRaisesRegex(ValueError, "web"):
                needs["web"] = record
                verify(needs)
        del needs["web"]
        with self.assertRaisesRegex(ValueError, "web"):
            verify(needs)
        needs["web"] = {"result": "skipped"}
        needs["new-job"] = {"result": "success"}
        with self.assertRaisesRegex(ValueError, "new-job"):
            verify(needs)

    def test_full_run_requires_every_flag_and_successful_dependency(self):
        checks = classify_paths([b".github/workflows/ci.yml"])
        needs = needs_for(checks, JOBS)
        verify(needs)
        for job in needs:
            for result in ("skipped", "failure", "cancelled"):
                with self.subTest(job=job, result=result), self.assertRaisesRegex(ValueError, job):
                    verify({**needs, job: {"result": result}})
            with self.subTest(missing=job), self.assertRaisesRegex(ValueError, job):
                verify({key: data for key, data in needs.items() if key != job})
        for flag in set(CHECKS) - {"full"}:
            with self.subTest(flag=flag), self.assertRaisesRegex(ValueError, "full"):
                verify(needs_for({**checks, flag: False}, JOBS))

    def test_invalid_or_inconsistent_selection(self):
        checks = classify_paths([b"README.md"])
        needs = needs_for(checks)
        outputs = needs["classify"]["outputs"]
        encoded = outputs["checks"]
        for invalid in (None, checks, "", "{", "[]", "{}", json.dumps({**checks, "extra": False}),
                        json.dumps({**checks, "web": 0}), json.dumps({**checks, "web": "false"}),
                        '{"web":true,' + encoded[1:]):
            with self.subTest(invalid=invalid), self.assertRaises(ValueError):
                outputs["checks"] = invalid
                verify(needs)
        outputs["checks"] = encoded
        for flag in CHECKS:
            with self.subTest(flag=flag), self.assertRaisesRegex(ValueError, flag):
                outputs[flag] = "true"
                verify(needs)
            outputs[flag] = "false"
        del outputs["ui"]
        with self.assertRaisesRegex(ValueError, "ui"):
            verify(needs)

    def test_entrypoint_requires_valid_needs(self):
        payload = json.dumps(needs_for(classify_paths([b"README.md"])))
        for raw, expected in ((payload, 0), ("{}", 1), ("{", 1)):
            env = {"NEEDS_JSON": raw}
            with self.subTest(raw=raw), patch.dict(os.environ, env), \
                    redirect_stderr(StringIO()), redirect_stdout(StringIO()):
                self.assertEqual(main(), expected)


if __name__ == "__main__":
    unittest.main()

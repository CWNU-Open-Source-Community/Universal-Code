from __future__ import annotations

import tempfile
import unittest
from contextlib import redirect_stderr
from io import StringIO
from pathlib import Path

import verify_pinned_tests as verifier


WORKFLOW = Path(".github/workflows/ci.yml")
SOURCES = {
    "internal/one/a_test.go": "package one\n\nfunc TestPresent(t *testing.T) {}\n",
    "internal/one/windows_test.go": "//go:build windows\n\npackage one\n\nfunc TestWindowsOnly(t *testing.T) {}\n",
    "internal/one/fuzz_test.go": "package one\n\nfunc FuzzParser(f *testing.F) {}\n\nfunc ExampleOpen() {}\n",
    "internal/two/b_test.go": "package two\n\nfunc TestOther(t *testing.T) {}\n",
}


class PinnedTestsTests(unittest.TestCase):
    def repository(self, sources=SOURCES) -> Path:
        directory = tempfile.TemporaryDirectory()
        self.addCleanup(directory.cleanup)
        root = Path(directory.name)
        for name, content in sources.items():
            path = root / name
            path.parent.mkdir(parents=True, exist_ok=True)
            path.write_text(content, encoding="utf-8")
        return root

    def test_folded_lines_form_one_command_and_inline_blocks_stay_alone(self):
        text = ("jobs:\n  a:\n    runs-on: ubuntu-latest\n    steps:\n      - run: >-\n"
                "          go test -count=1\n          ./internal/one\n          -run '^TestOne$'\n"
                "      - run: go test ./internal/two -run '^TestTwo$'\n")
        self.assertEqual(verifier.run_blocks(text), [
            (True, [(6, "go test -count=1"), (7, "./internal/one"), (8, "-run '^TestOne$'")]),
            (True, [(9, "go test ./internal/two -run '^TestTwo$'")]),
        ])

    def test_powershell_arrays_and_backtick_continuations_are_one_command(self):
        content = [(3, "$pinned = @("), (4, "'TestOne'"), (5, "'TestTwo'"), (6, ")"),
                   (7, "go test -v ./internal/app `"), (8, "-run ('^(' + ($pinned -join '|') + ')$')")]
        runs = verifier.pinned_runs("ci.yml", False, content)
        self.assertEqual([(run.location, run.pattern, run.packages) for run in runs],
                         [("ci.yml:7", "^(TestOne|TestTwo)$", ["./internal/app"])])

    def test_flags_with_or_without_a_value_do_not_swallow_a_package(self):
        content = [(1, "go test -count=1 -race ./internal/runner -timeout 10m -run 'TestPrefix.*Suffix'"),
                   (2, "go test -tags desktop ./cmd/tool -run '^TestOne$'")]
        self.assertEqual([(run.pattern, run.packages) for run in verifier.pinned_runs("ci.yml", False, content)],
                         [("TestPrefix.*Suffix", ["./internal/runner"]), ("^TestOne$", ["./cmd/tool"])])

    def test_go_test_is_found_behind_the_words_in_front_of_it(self):
        content = [(1, "CGO_ENABLED=1 go test ./internal/one -run='^TestPresent$'"),
                   (2, "timeout 10m go test ./internal/one -run '^TestWindowsOnly$'"),
                   (3, "if ! go test ./internal/one -run '^TestPresent$'; then exit 1; fi"),
                   (4, "( cd x && go test ./internal/two -run '^TestOther$' )")]
        self.assertEqual([(run.location, run.pattern, run.packages) for run in verifier.pinned_runs("ci.yml", False, content)],
                         [("ci.yml:1", "^TestPresent$", ["./internal/one"]),
                          ("ci.yml:2", "^TestWindowsOnly$", ["./internal/one"]),
                          ("ci.yml:3", "^TestPresent$", ["./internal/one"]),
                          ("ci.yml:4", "^TestOther$", ["./internal/two"])])

    def test_continuations_and_plain_multiline_values_form_one_command(self):
        text = ("jobs:\n  check:\n    steps:\n      - run: |\n          go test ./internal/one \\\n"
                "            -run '^TestPresent$'\n      - run: go test ./internal/two\n"
                "          -run '^TestOther$'\n")
        runs = [run for folded, content in verifier.run_blocks(text)
                for run in verifier.pinned_runs("ci.yml", folded, content)]
        self.assertEqual([(run.location, run.pattern, run.packages) for run in runs],
                         [("ci.yml:5", "^TestPresent$", ["./internal/one"]),
                          ("ci.yml:7", "^TestOther$", ["./internal/two"])])

    def test_a_comment_pins_nothing(self):
        content = [(1, "# go test ./internal/one -run '^TestRenamed$'"),
                   (2, "go test ./internal/one -run '^TestPresent$' # -run selects the tests"),
                   (3, "go test ./internal/two # go test ./internal/one -run '^TestRenamed$'")]
        self.assertEqual([(run.pattern, run.packages) for run in verifier.pinned_runs("ci.yml", False, content)],
                         [("^TestPresent$", ["./internal/one"])])

    def test_every_name_shape_must_match_one_declared_test(self):
        self.assertEqual(verifier.alternatives("^Test(A|B(C|D))$"), ("^", "$", ["TestA", "TestBC", "TestBD"]))
        self.assertEqual(verifier.alternatives("Prefix|Fragment"), ("", "", ["Prefix", "Fragment"]))
        self.assertEqual(verifier.dead_alternatives("^(TestPresent|TestRenamed)$", {"TestPresent"}), ["TestRenamed"])
        self.assertEqual(verifier.dead_alternatives("^TestReal(Scoped|Internet)Smoke$", {"TestRealScopedSmoke"}),
                         ["TestRealInternetSmoke"])
        self.assertEqual(verifier.dead_alternatives("Receipt(Golden|Compatibility).*Vectors",
                                                    {"TestEvidenceSetReceiptGoldenVectors"}),
                         ["ReceiptCompatibility.*Vectors"])
        self.assertEqual(verifier.dead_alternatives("^TestPrefix|Other", {"TestPrefixOne"}), ["Other"])
        with self.assertRaises(ValueError):
            verifier.dead_alternatives("^Test(A", {"TestA"})

    def test_yaml_quoting_around_a_command_does_not_hide_it(self):
        root = self.repository()
        head = "jobs:\n  check:\n    steps:\n"
        pattern = "^(TestPresent|TestRenamed)$"
        steps = {
            "double quotes": (f"      - run: \"go test ./internal/one -run '{pattern}'\"\n", 4),
            "single quotes": (f"      - run: 'go test ./internal/one -run \"{pattern}\"'\n", 4),
            "double quotes with escaped quotes": (f"      - run: \"go test ./internal/one -run \\\"{pattern}\\\"\"\n", 4),
            "double quotes and a comment": (f"      - run: \"go test ./internal/one -run '{pattern}'\" # keep\n", 4),
            "literal block with a comment": (f"      - run: | # ordinary comment\n          go test ./internal/one -run '{pattern}'\n", 5),
            "folded block with a comment": (f"      - run: >- # ordinary comment\n          go test ./internal/one\n          -run '{pattern}'\n", 5),
        }
        for name, (step, line) in steps.items():
            with self.subTest(step=name):
                self.assertEqual(verifier.verify(root, root / WORKFLOW, head + step),
                                 [f"{WORKFLOW.as_posix()}:{line}: `-run` alternative 'TestRenamed' matches no test "
                                  "in ./internal/one"])

    def test_a_flag_this_reader_never_sees_is_reported(self):
        root = self.repository()
        workflow = ("jobs:\n  check:\n    steps:\n"
                    "      - { run: go test ./internal/one -run '^TestRenamed$' }\n"
                    "      - run: |\n          $flags = @('-run', '^TestRenamed$')\n")
        unread = "a `-run` flag here belongs to no `go test` command this checker read, so its tests are not checked"
        self.assertEqual(verifier.verify(root, root / WORKFLOW, workflow),
                         [f"{WORKFLOW.as_posix()}:4: {unread}", f"{WORKFLOW.as_posix()}:6: {unread}"])

    def test_names_inside_comments_and_raw_strings_are_not_tests(self):
        hidden = "internal/one/hidden_test.go"
        root = self.repository(dict(SOURCES, **{hidden: (
            "package one\n\n/*\nfunc TestInBlockComment(t *testing.T) {}\n*/\n\n"
            "var fixture = `\nfunc TestInRawString(t *testing.T) {}\n`\n\n"
            "// func TestInLineComment(t *testing.T) {}\n"
            "const quoted = \"/*\"\nfunc TestAfterAQuotedCommentOpener(t *testing.T) {}\n")}))
        self.assertEqual(verifier.declared_tests(root / "internal/one"),
                         {"TestPresent", "TestWindowsOnly", "FuzzParser", "ExampleOpen", "TestAfterAQuotedCommentOpener"})

    def test_every_declared_test_file_counts_on_every_platform(self):
        self.assertEqual(verifier.declared_tests(self.repository() / "internal/one"),
                         {"TestPresent", "TestWindowsOnly", "FuzzParser", "ExampleOpen"})

    def test_repository_pins_are_reported_with_their_line(self):
        root = self.repository()
        workflow = ("jobs:\n  check:\n    steps:\n"
                    "      - run: go test ./internal/one -run '^(TestPresent|TestRenamed)$'\n"
                    "      - run: go test ./internal/two ./internal/one -run '^(TestOther|TestWindowsOnly)$'\n"
                    "      - run: go test -run '^TestAnywhere$'\n")
        self.assertEqual(verifier.verify(root, root / WORKFLOW, workflow), [
            f"{WORKFLOW.as_posix()}:4: `-run` alternative 'TestRenamed' matches no test in ./internal/one",
            f"{WORKFLOW.as_posix()}:6: `-run` '^TestAnywhere$' names no ./package, so its tests cannot be found",
        ])
        (root / WORKFLOW).parent.mkdir(parents=True)
        (root / WORKFLOW).write_text(workflow, encoding="utf-8")
        # A workflow may also use the longer extension.
        (root / WORKFLOW.with_name("release.yaml")).write_text(
            "jobs:\n  release:\n    steps:\n      - run: go test ./internal/one -run '^Test('\n", encoding="utf-8")
        with redirect_stderr(StringIO()) as stderr:
            self.assertEqual(verifier.main(["--root", str(root)]), 1)
        self.assertIn("TestRenamed", stderr.getvalue())
        self.assertIn(".github/workflows/release.yaml:4: cannot check `-run '^Test('`", stderr.getvalue())

    def test_unknown_run_expressions_fail_instead_of_passing(self):
        for block in ("go test ./internal/app -run $variable",
                      "go test ./internal/app -run \"$REGEX\"",
                      "go test ./internal/app -run ('^(' + ($unknown -join '|') + ')$')",
                      "go test ./internal/app -run",
                      "go test ./internal/app -run=",
                      "go test ./internal/app -run '^TestOne$' -run '^TestTwo$'",
                      "-run '^TestOne$' go test ./internal/app",
                      "go test ./internal/app -run ^(TestOne|TestTwo)$"):
            with self.subTest(block=block), self.assertRaises(ValueError):
                verifier.pinned_runs("ci.yml:1", False, [(1, block)])

    def test_repository_pins_still_exist(self):
        root = Path(__file__).resolve().parents[2]
        problems, pinned = [], 0
        for workflow in sorted((root / ".github" / "workflows").glob(verifier.WORKFLOW_GLOB)):
            text = workflow.read_text(encoding="utf-8")
            problems.extend(verifier.verify(root, workflow, text))
            pinned += sum(len(verifier.pinned_runs(workflow.name, *block)) for block in verifier.run_blocks(text))
        self.assertEqual(problems, [])
        # A workflow without any pinned test would make this check vacuous.
        self.assertGreaterEqual(pinned, 20)


if __name__ == "__main__":
    unittest.main()

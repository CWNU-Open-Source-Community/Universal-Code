#!/usr/bin/env python3
"""Fail when a test pinned by a workflow no longer exists.

`go test -run` stays green when only part of a pattern matches, so a renamed or
deleted test silently leaves its gate. Every `go test -run` in a workflow is
checked against the test functions declared in its packages: each alternative of
the pattern must match at least one of them. Workflow files are read as text, so
no Go toolchain is needed. A `-run` that this reader cannot follow fails the
check instead of passing it. Test names selected by run_go_checks.py are verified
when that plan executes and are not repeated here.
"""

from __future__ import annotations

import argparse
import re
import sys
from dataclasses import dataclass
from pathlib import Path

TEST_FUNCTION = re.compile(r"(?m)^func ((?:Test|Example|Fuzz)[A-Za-z0-9_]+)\(")
RUN_KEY = re.compile(r"^(?P<indent>\s*)(?:- )?run:(?P<rest>.*)$")
BLOCK_SCALAR = re.compile(r"[|>][-+0-9]*")
RUN_FLAG = re.compile(r"-{1,2}run")
# The same flag as it is written in a workflow, before any YAML is interpreted.
WRITTEN_RUN_FLAG = re.compile(r"(?<![\w.-])-{1,2}run(?![\w-])")
WORKFLOW_GLOB = "*.y*ml"
POWERSHELL_ARRAY = re.compile(r"\$(?P<name>[A-Za-z_][A-Za-z0-9_]*)\s*=\s*@\((?P<body>.*?)\)", re.S)
POWERSHELL_STRING = re.compile(r"'(?:[^']|'')*'")
VARIABLE = re.compile(r"\$(?:\{|[A-Za-z_])")
SEPARATORS = (";", "&&", "||", "|")


@dataclass
class PinnedRun:
    location: str
    pattern: str
    packages: list[str]


def declared_tests(directory: Path) -> set[str]:
    """Name every test function in a package, on every platform."""
    names: set[str] = set()
    for path in sorted(directory.glob("*_test.go")):
        names.update(TEST_FUNCTION.findall("\n".join(go_code(path.read_text(encoding="utf-8")))))
    return names


def go_code(text: str) -> list[str]:
    """Return the lines of a Go file that begin outside a block comment or a raw string.

    A commented-out test is not a test, and a raw string may hold Go source as
    data. Line comments need no handling: a declaration starts at column one.
    """
    kept: list[str] = []
    inside = ""
    for line in text.splitlines():
        starts_outside = inside == ""
        index = 0
        while index < len(line):
            if inside == "block":
                end = line.find("*/", index)
                if end < 0:
                    break
                inside, index = "", end + 2
            elif inside == "raw":
                end = line.find("`", index)
                if end < 0:
                    break
                inside, index = "", end + 1
            elif line.startswith("//", index):
                break
            elif line.startswith("/*", index):
                inside, index = "block", index + 2
            elif line[index] == "`":
                inside, index = "raw", index + 1
            elif line[index] in "\"'":
                quote = line[index]
                index += 1
                while index < len(line) and line[index] != quote:
                    index += 2 if line[index] == "\\" else 1
                index += 1
            else:
                index += 1
        if starts_outside:
            kept.append(line)
    return kept


def run_blocks(text: str) -> list[tuple[bool, list[tuple[int, str]]]]:
    """Return each `run:` block as its folded flag and its numbered lines."""
    lines = text.splitlines()
    blocks: list[tuple[bool, list[tuple[int, str]]]] = []
    index = 0
    while index < len(lines):
        match = RUN_KEY.match(lines[index])
        if match is None:
            index += 1
            continue
        # Content is indented past the key, not past a value on the same line.
        key_column = match.end("indent") + (2 if match.group(0)[match.end("indent"):].startswith("- ") else 0)
        rest = match["rest"].strip()
        index += 1
        # A block scalar may carry a YAML comment after its indicator.
        indicator = rest.partition("#")[0].strip() if rest[:1] in "|>" else ""
        if not BLOCK_SCALAR.fullmatch(indicator):
            # A plain or quoted value continues on lines indented past its key.
            content = [(index, rest)] if rest else []
            while index < len(lines) and lines[index].strip() \
                    and len(lines[index]) - len(lines[index].lstrip()) > key_column:
                content.append((index + 1, lines[index].strip()))
                index += 1
            if content:
                value = yaml_scalar(" ".join(text for _, text in content))
                blocks.append((True, [(content[0][0], value)] + [(number, "") for number, _ in content[1:]]))
            continue
        content: list[tuple[int, str]] = []
        while index < len(lines):
            line = lines[index]
            if line.strip() and len(line) - len(line.lstrip()) <= key_column:
                break
            content.append((index + 1, line.strip()))
            index += 1
        blocks.append((rest.startswith(">"), content))
    return blocks


def yaml_scalar(text: str) -> str:
    """Return the value of a `run:` scalar, without the quoting YAML adds.

    Only an outer pair of quotes is removed and what follows it is dropped as a
    comment. Nothing else about YAML is interpreted.
    """
    quote = text[:1]
    if quote not in "\"'":
        return text
    value: list[str] = []
    index = 1
    while index < len(text):
        if quote == '"' and text[index:index + 2] in ('\\"', "\\\\"):
            value.append(text[index + 1])
            index += 2
        elif text[index] == quote:
            if quote == "'" and text[index + 1:index + 2] == quote:
                value.append(quote)
                index += 2
                continue
            break
        else:
            value.append(text[index])
            index += 1
    return "".join(value)


def logical_lines(folded: bool, content: list[tuple[int, str]]) -> list[tuple[int, str]]:
    """Return the lines a shell runs.

    YAML folds a block's consecutive lines into one. Bash continues a line
    that ends in a backslash and PowerShell one that ends in a backtick. A
    blank or comment line ends a command in both styles.
    """
    content = [(number, "" if text.startswith("#") else text) for number, text in content]
    result: list[tuple[int, str]] = []
    if folded:
        group: list[str] = []
        start = 0
        for number, text in content:
            if not text:
                if group:
                    result.append((start, " ".join(group)))
                group = []
                continue
            if not group:
                start = number
            group.append(text)
        if group:
            result.append((start, " ".join(group)))
        return result
    index = 0
    while index < len(content):
        number, text = content[index]
        index += 1
        if not text:
            continue
        parts = [text]
        while text.endswith(("`", "\\")) and index < len(content):
            text = content[index][1]
            index += 1
            if text:
                parts[-1] = parts[-1][:-1]
                parts.append(text)
        result.append((number, " ".join(parts)))
    return result


def shell_tokens(command: str) -> list[str]:
    """Split a shell command into words.

    Quoted text is one word without its quotes. Parentheses and command
    separators stand alone so that they can be told from quoted text. A
    comment ends the command.
    """
    tokens: list[str] = []
    index = 0
    while index < len(command):
        character = command[index]
        if character.isspace():
            index += 1
        elif character in "'\"":
            quote, index = character, index + 1
            value = []
            while index < len(command) and command[index] != quote:
                value.append(command[index])
                index += 1
            tokens.append("".join(value))
            index += 1
        elif character in "(),":
            tokens.append(character)
            index += 1
        elif character in ";|&":
            tokens.append("&&" if command[index:index + 2] == "&&" else character)
            index += 2 if command[index:index + 2] == "&&" else 1
        else:
            # A comment ends the command in both shells.
            if command[index] == "#":
                break
            end = index
            while end < len(command) and not command[end].isspace() and command[end] not in "'\"(),;|&":
                end += 1
            tokens.append(command[index:end])
            index = end
    return tokens


def go_test_commands(line: str) -> list[list[str]]:
    """Return the words of each command that runs `go test`.

    A command is found by its `go test` pair, not by its start, so words in
    front of it, such as an environment assignment, `timeout` or `if !`, stay.
    """
    commands: list[list[str]] = []
    current: list[str] = []
    depth = 0
    for token in shell_tokens(line):
        if token == "(":
            depth += 1
        elif token == ")":
            depth -= 1
        elif depth == 0 and token in SEPARATORS:
            if go_test_at(current) is not None:
                commands.append(current)
            current = []
            continue
        current.append(token)
    if go_test_at(current) is not None:
        commands.append(current)
    return commands


def go_test_at(tokens: list[str]) -> int | None:
    """Return where the `go test` pair starts, or None."""
    return next((index for index in range(len(tokens) - 1) if tokens[index:index + 2] == ["go", "test"]), None)


def pinned_runs(label: str, folded: bool, content: list[tuple[int, str]]) -> list[PinnedRun]:
    """Describe every `go test -run` in one `run:` block."""
    arrays = {match["name"]: [text[1:-1].replace("''", "'") for text in POWERSHELL_STRING.findall(match["body"])]
              for match in POWERSHELL_ARRAY.finditer("\n".join(text for _, text in content))}
    runs: list[PinnedRun] = []
    for number, line in logical_lines(folded, content):
        for tokens in go_test_commands(line):
            where = f"{label}:{number}"
            packages: list[str] = []
            pattern: str | None = None
            index = go_test_at(tokens) + 2
            while index < len(tokens):
                token = tokens[index]
                flag, _, attached = token.partition("=")
                if RUN_FLAG.fullmatch(flag):
                    if attached:
                        pattern, index = attached, index + 1
                    elif index + 1 >= len(tokens):
                        raise ValueError(f"{where}: `-run` has no pattern")
                    elif tokens[index + 1] == "(":
                        pattern, index = expression(tokens, index + 1, arrays, where)
                    else:
                        pattern, index = tokens[index + 1], index + 2
                        # An unquoted `^(A|B)$` reaches the shell as separate
                        # words and leaves only its first one as the pattern.
                        if index < len(tokens) and tokens[index] == "(" \
                                and tokens[:index].count("(") == tokens[:index].count(")"):
                            raise ValueError(f"{where}: the `-run` pattern after {pattern!r} is not quoted")
                    if VARIABLE.search(pattern):
                        raise ValueError(f"{where}: `-run` uses the variable pattern {pattern!r}")
                elif token.startswith("./"):
                    packages.append(token)
                    index += 1
                elif token.startswith("-") and index + 1 < len(tokens) and not tokens[index + 1].startswith(("-", "./")):
                    index += 2
                else:
                    index += 1
            # Each `-run` that is not read here is a gate that could be lost.
            if sum(1 for token in tokens if RUN_FLAG.fullmatch(token.partition("=")[0])) != int(pattern is not None):
                raise ValueError(f"{where}: `go test -run` is written in a form this checker cannot read")
            if pattern is not None:
                runs.append(PinnedRun(where, pattern, packages))
    return runs


def expression(tokens: list[str], start: int, arrays: dict[str, list[str]], location: str) -> tuple[str, int]:
    """Evaluate a PowerShell `-run` expression built from an array of test names."""
    parts: list[tuple[str, str]] = []
    depth, index = 0, start
    while index < len(tokens):
        token = tokens[index]
        if token == "(":
            depth += 1
        elif token == ")":
            depth -= 1
            if depth == 0:
                break
        elif token.startswith("$"):
            parts.append(("array", token[1:]))
        elif index > start and tokens[index - 1] == "-join":
            parts.append(("separator", token))
        elif token not in ("+", ",", "-join"):
            parts.append(("literal", token))
        index += 1
    if depth != 0 or not any(kind == "array" for kind, _ in parts):
        raise ValueError(f"{location}: `-run` uses an expression without a known test array")
    pattern: list[str] = []
    for position, (kind, value) in enumerate(parts):
        if kind == "separator":
            continue
        if kind == "literal":
            pattern.append(value)
            continue
        if not arrays.get(value):
            raise ValueError(f"{location}: `-run` uses the undefined PowerShell array ${value}")
        separator = next((other for kind, other in parts[position + 1:] if kind == "separator"), "|")
        pattern.append(separator.join(arrays[value]))
    return "".join(pattern), index + 1


def alternatives(pattern: str) -> tuple[str, str, list[str]]:
    """Return a pattern's anchors and each name shape that it can select.

    `^(A|B(C|D))` yields A, BC and BD. A part without a choice, such as a
    prefix or a fragment, stays as it is.
    """
    lead, tail, body = "", "", pattern
    if body.startswith("^"):
        lead, body = "^", body[1:]
    if body.endswith("$") and not body.endswith(r"\$"):
        tail, body = "$", body[:-1]
    return lead, tail, expand(body)


def expand(expression: str) -> list[str]:
    """Keep one alternative of every choice at a time."""
    parts = [part for part in split_top_level(expression) if part]
    if len(parts) > 1:
        return [variant for part in parts for variant in expand(part)]
    group = alternating_group(expression)
    if group is None:
        return [expression]
    start, end, parts = group
    return [variant for part in parts
            for variant in expand(expression[:start] + part + expression[end:])]


def alternating_group(expression: str) -> tuple[int, int, list[str]] | None:
    """Find the first group with a choice, with its span and its alternatives."""
    depth, start, index = 0, 0, 0
    while index < len(expression):
        character = expression[index]
        if character == "\\":
            index += 2
            continue
        if character == "[":
            index += 1
            while index < len(expression) and expression[index] != "]":
                index += 1
            continue
        if character == "(":
            if depth == 0:
                start = index
            depth += 1
        elif character == ")":
            depth -= 1
            if depth == 0:
                inner = expression[start + 1:index]
                plain = inner.startswith("?:")
                content = inner[2:] if inner.startswith("?") else inner
                parts = [part for part in split_top_level(content) if part]
                if len(parts) > 1 and (plain or not inner.startswith("?")):
                    return start, index + 1, parts
                nested = alternating_group(content)
                if nested is not None:
                    offset = start + 1 + len(inner) - len(content)
                    return offset + nested[0], offset + nested[1], nested[2]
        index += 1
    return None


def split_top_level(expression: str) -> list[str]:
    """Split on alternatives outside parentheses and character classes."""
    parts: list[str] = []
    current: list[str] = []
    depth = 0
    index = 0
    while index < len(expression):
        character = expression[index]
        if character == "\\":
            current.append(expression[index:index + 2])
            index += 2
            continue
        if character in "([":
            depth += 1
        elif character in ")]":
            depth -= 1
        elif depth == 0 and character == "|":
            parts.append("".join(current))
            current = []
            index += 1
            continue
        current.append(character)
        index += 1
    parts.append("".join(current))
    return parts


def dead_alternatives(pattern: str, names: set[str]) -> list[str]:
    """Return each name shape of a pattern that matches no declared test."""
    lead, tail, shapes = alternatives(pattern)
    dead = []
    for shape in shapes:
        try:
            compiled = re.compile(f"{lead}(?:{shape}){tail}")
        except re.error as error:
            raise ValueError(f"cannot check `-run {pattern!r}`: {error}") from error
        if not any(compiled.search(name) for name in names):
            dead.append(shape)
    return dead


def verify(root: Path, workflow: Path, text: str | None = None) -> list[str]:
    """Report every pinned test alternative that no longer exists."""
    if text is None:
        text = workflow.read_text(encoding="utf-8")
    shown = workflow.relative_to(root).as_posix() if workflow.is_absolute() else workflow.as_posix()
    problems: list[str] = []
    # Whatever way a workflow spells a command, the flag is in its text. A flag
    # on a line that no read command accounts for is a gate lost unnoticed.
    accounted: set[int] = set()
    for folded, content in run_blocks(text):
        if not any(text for _, text in content):
            continue
        numbers = {number for number, _ in content}
        try:
            runs = pinned_runs(shown, folded, content)
        except ValueError as error:
            problems.append(str(error))
            # The block is already reported, so its flags count as accounted for.
            accounted |= numbers
            continue
        accounted |= {int(run.location.rpartition(":")[2]) for run in runs}
        if written_run_flags("\n".join(line for _, line in content)) == len(runs):
            accounted |= numbers
        for run in runs:
            if not run.packages:
                problems.append(f"{run.location}: `-run` {run.pattern!r} names no ./package, "
                                "so its tests cannot be found")
                continue
            names: set[str] = set()
            for package in run.packages:
                names.update(declared_tests(root / package))
            try:
                dead = dead_alternatives(run.pattern, names)
            except ValueError as error:
                problems.append(f"{run.location}: {error}")
                continue
            for alternative in dead:
                problems.append(f"{run.location}: `-run` alternative {alternative!r} matches no test in "
                                f"{' '.join(run.packages)}")
    for number, line in enumerate(text.splitlines(), start=1):
        if number not in accounted and WRITTEN_RUN_FLAG.search(line) and not line.lstrip().startswith("#"):
            problems.append(f"{shown}:{number}: a `-run` flag here belongs to no `go test` command this checker "
                            "read, so its tests are not checked")
    return problems


def written_run_flags(text: str) -> int:
    """Count the `-run` flags on the lines of a workflow that are not comments."""
    return sum(len(WRITTEN_RUN_FLAG.findall(line)) for line in text.splitlines()
               if not line.lstrip().startswith("#"))


def main(argv: list[str] | None = None) -> int:
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--root", type=Path, default=Path.cwd())
    args = parser.parse_args(argv)
    problems = []
    for workflow in sorted((args.root / ".github" / "workflows").glob(WORKFLOW_GLOB)):
        problems.extend(verify(args.root, workflow))
    for problem in problems:
        print(problem, file=sys.stderr)
    return 1 if problems else 0


if __name__ == "__main__":
    raise SystemExit(main())

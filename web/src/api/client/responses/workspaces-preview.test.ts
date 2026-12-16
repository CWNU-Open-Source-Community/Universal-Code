import { APIRequestError } from "../protocol";
import { parseWorkspaceExplorer } from "./workspaces";

function snapshot(path: string, content: string) {
  const bytes = new TextEncoder().encode(content).length;
  return {
    protocol_version: "workspace_explorer.v1", workspace_id: "ws", path, kind: "file",
    content, entries: [], total_bytes: bytes, returned_bytes: bytes, truncated: false,
    redaction_count: 0, root_path_exposed: false, provenance: {
      version: "context_provenance.v1", source_kind: "workspace_file", source_ref: path,
      content_sha256: "a".repeat(64), instruction_authorized: false,
    },
  };
}

it.each(["site/page.HTML", "home.htm", "view.SvG"])("allows a complete 256 KiB workspace preview for %s", (path) => {
  const body = "a".repeat(256 * 1024 - 3) + "界";
  const file = snapshot(path, body);
  expect(() => parseWorkspaceExplorer(file, "ws", path)).toThrow(APIRequestError);
  expect(parseWorkspaceExplorer(file, "ws", path, "static")).toEqual(file);
  expect(() => parseWorkspaceExplorer(snapshot(path, body + "b"), "ws", path, "static")).toThrow(APIRequestError);
  expect(() => parseWorkspaceExplorer({ ...file, returned_bytes: body.length }, "ws", path, "static")).toThrow(APIRequestError);
});

it.each(["page.xhtml", "image.svg.txt", "folder.html/note.md"])("keeps the existing projection bound for %s", (path) => {
  const file = snapshot(path, "a".repeat(128 * 1024));
  expect(parseWorkspaceExplorer(file, "ws", path)).toEqual(file);
  expect(parseWorkspaceExplorer(file, "ws", path, "static")).toEqual(file);
  expect(() => parseWorkspaceExplorer(snapshot(path, file.content + "x"), "ws", path)).toThrow(APIRequestError);
  expect(() => parseWorkspaceExplorer(snapshot(path, file.content + "x"), "ws", path, "static")).toThrow(APIRequestError);
});

it("preserves truncation, redaction and path authority in large preview responses", () => {
  const path = "page.html";
  const file = { ...snapshot(path, "a".repeat(256 * 1024)), truncated: true,
    total_bytes: 256 * 1024 + 1, redaction_count: 1 };
  expect(parseWorkspaceExplorer(file, "ws", path, "static")).toEqual(file);
  expect(() => parseWorkspaceExplorer(file, "ws", "other.html", "static")).toThrow(APIRequestError);
  expect(() => parseWorkspaceExplorer({ ...file, root_path_exposed: true }, "ws", path, "static")).toThrow(APIRequestError);
  expect(() => parseWorkspaceExplorer({ ...file, truncated: false }, "ws", path, "static")).toThrow(APIRequestError);
});

it("keeps the original source projection when the static preview was not requested", () => {
  const path = "page.html";
  const file = { ...snapshot(path, "a".repeat(64 * 1024)), truncated: true, total_bytes: 256 * 1024 };
  expect(parseWorkspaceExplorer(file, "ws", path)).toEqual(file);
  const tooLarge = snapshot(path, "a".repeat(128 * 1024 + 1));
  expect(() => parseWorkspaceExplorer(tooLarge, "ws", path)).toThrow(APIRequestError);
  expect(parseWorkspaceExplorer(tooLarge, "ws", path, "static")).toEqual(tooLarge);
});

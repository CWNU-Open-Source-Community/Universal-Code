// Native workspace, run and terminal IDs are opaque; the bridge accepts the same shape for each.
export function validWorkspaceID(value: unknown): value is string {
  // Go's TrimSpace also strips NEXT LINE (U+0085); its JSON decoder replaces unpaired surrogates.
  return typeof value === "string" && value.length > 0 && value.length <= 256 &&
    !/[\s\u0000-\u001f\u007f\u0085\p{Surrogate}]/u.test(value);
}

import type { DiffOnMount, OnMount } from "@monaco-editor/react";

// Monaco stops painting a view line after 10,000 UTF-16 code units. Wrap
// affected documents visually, leaving the limit and model text intact.
const lineLimit = 10_000;

export function hasLongProposalLine(text = ""): boolean {
  if (text.length <= lineLimit) return false;
  let start = 0;
  for (let i = 0; i < text.length; i++) {
    if (text[i] === "\n" || text[i] === "\r") start = i + 1;
    else if (i - start >= lineLimit) return true;
  }
  return false;
}

export const keepProposalCaretVisible: OnMount = (editor, monaco) => {
  // A paste can turn wrapping on after Monaco has already revealed the edit.
  // Let the new view lines settle before checking the current caret.
  const reveal = () => queueMicrotask(() => {
    if (!editor.getModel() || !editor.hasTextFocus()) return;
    const position = editor.getPosition();
    if (position) editor.revealPositionInCenterIfOutsideViewport(position, monaco.editor.ScrollType.Immediate);
  });
  editor.onDidChangeConfiguration((event) => {
    if (event.hasChanged(monaco.editor.EditorOption.wordWrap)) reveal();
  });

  // The first saved-draft notice can take a row from a narrow editor. Only
  // restore a caret the resize just hid, respecting a user's manual scroll.
  let height = editor.getLayoutInfo().height;
  editor.onDidLayoutChange((layout) => {
    const previous = height;
    height = layout.height;
    if (height <= 0 || height >= previous || !editor.hasTextFocus()) return;
    const position = editor.getPosition();
    const caret = position && editor.getScrolledVisiblePosition(position);
    if (!caret || caret.top < 0 || caret.left < layout.contentLeft || caret.left >= layout.width) return;
    const bottom = caret.top + caret.height;
    if (bottom > height && bottom <= previous) reveal();
  });
};

export const keepOriginalWrapped: DiffOnMount = (editor, monaco) => {
  // Inline mode disables wrapping on the hidden original. When switching
  // to split view Monaco restores only the lower-priority override.
  const left = editor.getOriginalEditor();
  const restoreWrap = () => {
    const { wordWrapOverride1, wordWrapOverride2 } = left.getRawOptions();
    if (wordWrapOverride1 === "on" && wordWrapOverride2 === "off") {
      left.updateOptions({ wordWrapOverride2: "inherit" });
    }
  };
  left.onDidChangeConfiguration((event) => {
    if (event.hasChanged(monaco.editor.EditorOption.wordWrapOverride1)) restoreWrap();
  });
  restoreWrap();
};

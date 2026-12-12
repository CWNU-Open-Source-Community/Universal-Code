import { useLayoutEffect, useRef } from "react";
import { DiffEditor, type DiffEditorProps, type MonacoDiffEditor } from "@monaco-editor/react";

type ProposalDiffProps = Pick<DiffEditorProps, "language" | "original" | "modified" | "options" | "theme">;

export function FileProposalDiff({ language, original, modified, options, theme }: ProposalDiffProps) {
  const editorRef = useRef<MonacoDiffEditor | null>(null);
  useLayoutEffect(() => () => {
    // @monaco-editor/react 4.7 releases attached models in its passive cleanup.
    // Detach our private, pathless pair first and leave widget disposal to the wrapper.
    const editor = editorRef.current;
    editorRef.current = null;
    const models = editor?.getModel();
    if (!editor || !models) return;
    editor.setModel(null);
    models.original.dispose();
    models.modified.dispose();
  }, []);

  return <DiffEditor height="100%" language={language} original={original} modified={modified}
    options={options} theme={theme} onMount={(editor) => { editorRef.current = editor; }} />;
}

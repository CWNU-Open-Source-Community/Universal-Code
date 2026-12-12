export const maxHighlightLength = 50_000;

const languages = new Map(Object.entries({
  go: "go", ts: "typescript", tsx: "typescript", js: "javascript", jsx: "javascript",
  json: "json", md: "markdown", py: "python", rs: "rust", css: "css", html: "html",
  yaml: "yaml", yml: "yaml", sh: "shell", ps1: "powershell", sql: "sql", xml: "xml",
}));

export function languageForPath(path: string): string {
  const extension = /\.([^./]+)$/u.exec(path)?.[1];
  return (extension && languages.get(extension.toLowerCase())) ?? "plaintext";
}

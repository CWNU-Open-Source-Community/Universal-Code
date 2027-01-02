import DOMPurify from "dompurify";
import type { ReactNode } from "react";
import { highlightCode } from "../v2/components/syntax-highlight";

// A compact JSON array can emit nearly one span per character even below
// the source length limit. Count generated tags before building either tree.
const maxSourceTokens = 8192;

// Parse the whole file so a multiline string or comment keeps its scope across rows.
// Only text and token classes reach React. Quoting still uses the original snapshot.
export function highlightSourceLines(source: string, language: string): ReactNode[][] | undefined {
  const markup = highlightCode(source, language);
  if (!markup) return;
  let tokens = 0;
  for (let i = markup.indexOf("<span"); i !== -1; i = markup.indexOf("<span", i + 5)) {
    if (++tokens > maxSourceTokens) return;
  }
  if (!tokens) return;
  const fragment = DOMPurify.sanitize(markup.replaceAll("\r", "&#13;"), {
    ALLOWED_TAGS: ["span"], ALLOWED_ATTR: ["class"], RETURN_DOM_FRAGMENT: true, FORCE_BODY: true,
  });
  if (!fragment || fragment.textContent !== source) return;

  const lines: ReactNode[][] = [[]];
  const walker = document.createTreeWalker(fragment, NodeFilter.SHOW_TEXT);
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const className = node.parentElement?.className;
    node.nodeValue!.split("\n").forEach((text, index) => {
      if (index) lines.push([]);
      if (!text) return;
      const line = lines[lines.length - 1];
      line.push(className ? <span className={className} key={line.length}>{text}</span> : text);
    });
  }
  return lines;
}

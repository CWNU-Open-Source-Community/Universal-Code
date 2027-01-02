// Like Go strings.ToLower in searchProjectedContent, use simple lowercase per
// code point. JS otherwise expands İ and changes Σ in final position.
function searchText(value: string) {
  return value.replaceAll("İ", "i").replaceAll("Σ", "σ").toLowerCase();
}

function matchBounds(content: Element, term: string) {
  const start = searchText(content.textContent ?? "").indexOf(searchText(term));
  if (start < 0) return;
  // A hit may span multiple syntax tokens. Measure only this line without
  // replacing its text nodes or changing the selection used for file quotes.
  const range = content.ownerDocument.createRange();
  const walker = content.ownerDocument.createTreeWalker(content, NodeFilter.SHOW_TEXT);
  let offset = 0;
  for (let node = walker.nextNode(); node; node = walker.nextNode()) {
    const end = offset + (node.nodeValue?.length ?? 0);
    if (offset <= start && start < end) range.setStart(node, start - offset);
    if (start + term.length <= end) {
      range.setEnd(node, start + term.length - offset);
      return range.getBoundingClientRect();
    }
    offset = end;
  }
}

export function revealSourceLine(line: HTMLElement, term: string) {
  const behavior = window.matchMedia?.("(prefers-reduced-motion: reduce)")?.matches ? "instant" : "smooth";
  const reader = line.closest<HTMLElement>(".explorer-file-lines");
  if (!reader || reader.scrollWidth <= reader.clientWidth) {
    line.scrollIntoView?.({ block: "center", behavior });
    return;
  }

  // Every grid row is as wide as the longest line. Its bounding box alone
  // can be visible even when the text is entirely behind the sticky gutter.
  const viewport = reader.getBoundingClientRect();
  const row = line.getBoundingClientRect();
  const leftEdge = row.left + reader.scrollLeft;
  const rightEdge = viewport.left + reader.clientLeft + reader.clientWidth;
  const content = line.querySelector(".explorer-line-content")!;
  const hit = term && matchBounds(content, term);
  let left = reader.scrollLeft;
  if (hit) {
    if (hit.left < leftEdge || hit.right > rightEdge) {
      left = hit.left - row.left - Math.max(0, (rightEdge - leftEdge - hit.width) / 2);
    }
  } else if (left > 0) {
    const text = content.ownerDocument.createRange();
    text.selectNodeContents(content);
    if (text.getBoundingClientRect().right <= leftEdge) left = 0;
  }
  const top = reader.scrollTop + row.top - viewport.top - reader.clientTop + (row.height - reader.clientHeight) / 2;
  reader.scrollIntoView({ block: "nearest", behavior });
  reader.scrollTo({ left, top, behavior });
}

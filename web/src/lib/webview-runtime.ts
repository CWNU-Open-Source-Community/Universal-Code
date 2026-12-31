// WebView2 94 predates Array.findLast. Load it before UC and the rich-text
// editor, which also uses this method when processing a transaction.
import "core-js/modules/es.array.find-last.js";

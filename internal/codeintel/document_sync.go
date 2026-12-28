package codeintel

import (
	"encoding/json"
	"unicode/utf16"
)

type documentSyncKind int

const (
	syncNone documentSyncKind = iota
	syncFull
	syncIncremental
)

type documentSyncOptions struct {
	OpenClose bool             `json:"openClose"`
	Change    documentSyncKind `json:"change"`
}

func parseDocumentSync(raw json.RawMessage) documentSyncOptions {
	var options documentSyncOptions
	var kind documentSyncKind
	if json.Unmarshal(raw, &kind) == nil {
		// Legacy numeric Full/Incremental include document open/close.
		options.OpenClose = kind == syncFull || kind == syncIncremental
		options.Change = kind
	} else if json.Unmarshal(raw, &options) != nil {
		return documentSyncOptions{}
	}
	if !options.OpenClose || (options.Change != syncFull && options.Change != syncIncremental) {
		options.Change = syncNone
	}
	return options
}

// LSP recognizes CR, LF and CRLF. A final line break starts an empty line.
func utf16DocumentEnd(text string) Position {
	var end Position
	var previous rune
	for _, r := range text {
		switch r {
		case '\r':
			end.Line++
			end.Character = 0
		case '\n':
			if previous != '\r' {
				end.Line++
			}
			end.Character = 0
		default:
			end.Character += utf16.RuneLen(r)
		}
		previous = r
	}
	return end
}

package application

import (
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
	"unicode/utf8"
)

func sanitizeControlledCommandEvidence(data []byte) string {
	return runner.SanitizeCommandEvidence(data)
}

func truncateUTF8Bytes(value string, limit int) string {
	if len(value) <= limit {
		return value
	}
	suffix := "\n[TRUNCATED BY UNIVERSAL-CODE]\n"
	target := limit - len(suffix)
	if target < 0 {
		target = 0
	}
	for target > 0 && !utf8.ValidString(value[:target]) {
		target--
	}
	return value[:target] + suffix
}

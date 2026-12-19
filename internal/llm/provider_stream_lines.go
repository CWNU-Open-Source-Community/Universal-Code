package llm

import (
	"bufio"
	"bytes"
)

// Scanner may buffer complete lines and an unterminated tail from a single
// Read returning both bytes and an error. Preserve complete frames in order;
// only the tail must defer to the read failure instead of its JSON parser.
type providerStreamLines struct{ terminated bool }

func (s *providerStreamLines) split(data []byte, atEOF bool) (int, []byte, error) {
	advance, token, err := bufio.ScanLines(data, atEOF)
	if token != nil {
		s.terminated = advance > 0 && data[advance-1] == '\n'
	}
	return advance, token, err
}

// SSE has three valid line endings (CR, LF and CRLF) and allows one UTF-8
// BOM at the start of the stream. Keep this separate from NDJSON framing.
type sseStreamLines struct {
	afterCR, started, terminated bool
}

func (s *sseStreamLines) split(data []byte, atEOF bool) (int, []byte, error) {
	if len(data) == 0 {
		return 0, nil, nil
	}
	skip := 0
	if s.afterCR {
		s.afterCR = false
		if data[0] == '\n' {
			skip = 1
			data = data[1:]
		}
	}
	end := bytes.IndexAny(data, "\r\n")
	advance := skip
	if end >= 0 {
		s.afterCR = data[end] == '\r'
		s.terminated = true
		advance += end + 1
	} else {
		if !atEOF || len(data) == 0 {
			return skip, nil, nil
		}
		end = len(data)
		advance += end
		s.terminated = false
	}
	line := data[:end]
	if !s.started {
		s.started = true
		line = bytes.TrimPrefix(line, []byte("\uFEFF"))
	}
	return advance, line, nil
}

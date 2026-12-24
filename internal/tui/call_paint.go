package tui

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"io"
	"os"
	"regexp"
	"strings"
	"sync"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
)

// Bubble Tea coalesces queued Views and drops rows/cells outside the viewport.
// Attach a private, zero-width OSC tag immediately after the real Call label,
// only in our own header/footer. The final writer strips it before output. A
// View that was superseded, cropped or never written cannot acknowledge a call.
const callMarkPrefix = "\x1b]777;uc-call:"

var callMarks = regexp.MustCompile(callMarkPrefix + "[0-9a-f]{32}\x07")

type callPaint struct {
	mu     sync.Mutex
	wanted application.ActiveCallInfo
	shown  application.ActiveCallInfo
	label  string
	tag    string
}

func samePaintedCall(a, b application.ActiveCallInfo) bool {
	return a.AttemptID != "" && a.SessionID == b.SessionID && sameActiveCallAttempt(a, b)
}

func (p *callPaint) marker(info application.ActiveCallInfo, label string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if !samePaintedCall(p.wanted, info) {
		var nonce [16]byte
		_, _ = rand.Read(nonce[:])
		p.wanted, p.label, p.tag = info, label, callMarkPrefix+hex.EncodeToString(nonce[:])+"\a"
	}
	return p.tag
}

func markCallLabel(row, controlText, label, mark string) string {
	if !strings.HasPrefix(controlText, label+" | ") {
		return row
	}
	return strings.Replace(row, label, label+mark, 1)
}

func (p *callPaint) wasShown(info application.ActiveCallInfo) bool {
	if p == nil {
		return false
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return samePaintedCall(p.shown, info)
}

type callOutput struct {
	*os.File // Preserve TTY detection, dimensions and raw-mode handling.
	paint    *callPaint
}

func newCallOutput() *callOutput { return &callOutput{os.Stdout, &callPaint{}} }

func (w *callOutput) Write(b []byte) (int, error) { return w.paint.write(w.File, b) }

func (p *callPaint) write(out io.Writer, b []byte) (int, error) {
	if !bytes.Contains(b, []byte(callMarkPrefix)) {
		return out.Write(b)
	}
	p.mu.Lock()
	tag, label := p.tag, p.label
	p.mu.Unlock()
	// Truncation can preserve a zero-width tag after dropping printed cells.
	// Require the whole label adjacent to its private tag in the emitted bytes.
	painted := tag != "" && bytes.Contains(b, []byte(label+tag))
	clean := callMarks.ReplaceAll(b, nil)
	n, err := out.Write(clean)
	if err != nil {
		return 0, err
	}
	if n != len(clean) {
		return 0, io.ErrShortWrite
	}
	if painted {
		p.mu.Lock()
		if tag == p.tag {
			p.shown = p.wanted
		}
		p.mu.Unlock()
	}
	return len(b), nil
}

package application

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"time"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/contextmgr"
)

// Interactive clients hold the whole response in memory. They must never mistake
// an early cutoff for a complete archive. The CLI can write unlimited rows to a file.
// Leave room for the response envelope below the HTTP API's 8 MiB cap.
const maxMemoryExportItemBytes = 7 << 20

func (s *ContextMemoryService) memoryExportHeader(ctx context.Context, f contextmgr.MemoryFilter) (ContextMemoryExport, error) {
	if s == nil || s.store == nil {
		return ContextMemoryExport{}, errors.New("long-term memory store is required")
	}
	if err := f.Validate(); err != nil {
		return ContextMemoryExport{}, err
	}
	if err := s.validateScope(ctx, f.Scope, f.ScopeID); err != nil {
		return ContextMemoryExport{}, err
	}
	return ContextMemoryExport{ProtocolVersion: "context_memory_export.v1", ExportedAt: time.Now().UTC(), Scope: f.Scope, ScopeID: f.ScopeID, Items: []contextmgr.Memory{}, CapabilityGrant: false}, nil
}

func (s *ContextMemoryService) Export(ctx context.Context, f contextmgr.MemoryFilter) (ContextMemoryExport, error) {
	out, err := s.memoryExportHeader(ctx, f)
	if err != nil {
		return ContextMemoryExport{}, err
	}
	remaining := maxMemoryExportItemBytes
	err = s.store.WalkContextMemoryExport(ctx, f, func(m contextmgr.Memory) error {
		if f.Limit > 0 && len(out.Items) >= f.Limit {
			return apperror.New(apperror.CodeResourceExhausted, "memory export exceeds the explicit record limit; omit limit for the complete export")
		}
		b, err := json.Marshal(m)
		if err != nil {
			return err
		}
		remaining -= len(b) + 1
		if remaining < 0 {
			return apperror.New(apperror.CodeResourceExhausted, "complete memory export exceeds the interactive size limit; use context memory export for the same scope")
		}
		out.Items = append(out.Items, m)
		return nil
	})
	if err != nil {
		return ContextMemoryExport{}, err
	}
	return out, nil
}

// WriteExportJSON streams the same public envelope a row at a time. A read or
// write failure deliberately leaves the document unfinished and is returned.
func (s *ContextMemoryService) WriteExportJSON(ctx context.Context, f contextmgr.MemoryFilter, w io.Writer) error {
	out, err := s.memoryExportHeader(ctx, f)
	if err != nil {
		return err
	}
	// Start with the public envelope itself; splice only its empty top-level
	// array. This keeps timestamps, scope escaping, and future envelope fields
	// identical to the non-streamed encoding.
	envelope, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return err
	}
	before, after, found := bytes.Cut(envelope, []byte("\n  \"items\": []"))
	if !found {
		return errors.New("invalid memory export envelope")
	}
	if _, err = w.Write(before); err != nil {
		return err
	}
	if _, err = io.WriteString(w, "\n  \"items\": ["); err != nil {
		return err
	}
	count := 0
	err = s.store.WalkContextMemoryExport(ctx, f, func(m contextmgr.Memory) error {
		if f.Limit > 0 && count >= f.Limit {
			return apperror.New(apperror.CodeResourceExhausted, "memory export exceeds explicit record limit")
		}
		b, err := json.MarshalIndent(m, "    ", "  ")
		if err != nil {
			return err
		}
		prefix := "\n    "
		if count > 0 {
			prefix = ",\n    "
		}
		if _, err = io.WriteString(w, prefix); err != nil {
			return err
		}
		_, err = w.Write(b)
		count++
		return err
	})
	if err != nil {
		return err
	}
	end := "]"
	if count > 0 {
		end = "\n  ]"
	}
	if _, err = io.WriteString(w, end); err != nil {
		return err
	}
	if _, err = w.Write(after); err != nil {
		return err
	}
	_, err = io.WriteString(w, "\n")
	return err
}

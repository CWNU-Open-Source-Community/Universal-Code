// Package providerhistory carries private, read-only Supervisor model history
// between the Store and application without adding state to public domain DTOs.
package providerhistory

import (
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

// Assistant is a model-history projection. Its tools are recorded historical
// results, never executable work or authority. JSON and formatting expose none
// of its fields, including the internal attempt identity.
type Assistant struct {
	Replay      *llm.ProviderReplay          `json:"-"`
	Rounds      []domain.SupervisorToolRound `json:"-"`
	RoundReplay map[int]*llm.ProviderReplay  `json:"-"`
	AttemptID   string                       `json:"-"`
}

func (Assistant) String() string   { return "<private assistant history>" }
func (Assistant) GoString() string { return "<private assistant history>" }

type CodingTurn struct {
	UserMessageID int64                `json:"-"`
	AttemptID     string               `json:"-"`
	Replay        llm.CodingTurnReplay `json:"-"`
}

func (CodingTurn) String() string   { return "<historical coding turn>" }
func (CodingTurn) GoString() string { return "<historical coding turn>" }

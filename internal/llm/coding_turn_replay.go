package llm

const MaxCodingTurnReplayBytes = 256 * 1024

// CodingTurnReplay describes the text-only suffix actually sent for an ordinary
// DeepSeek coding turn. The Store binds it to the accepted input and reply.
type CodingTurnReplay struct {
	BindingDigest string    `json:"binding_digest"`
	InputSHA256   string    `json:"input_sha256"`
	ReplySHA256   string    `json:"reply_sha256"`
	Messages      []Message `json:"messages"`
	Reply         string    `json:"reply,omitempty"`
}

func (CodingTurnReplay) String() string   { return "<coding turn replay>" }
func (CodingTurnReplay) GoString() string { return "<coding turn replay>" }

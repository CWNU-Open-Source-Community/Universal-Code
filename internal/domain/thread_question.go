package domain

import (
	"errors"
	"regexp"
	"strings"
	"unicode/utf8"
)

// Question IDs are local to the model's batch. The host request ID identifies
// the originating call round even when later turns reuse the same question ID.
type ThreadQuestion struct {
	ID       string   `json:"id"`
	Question string   `json:"question"`
	Options  []string `json:"options,omitempty"`
}

var questionIDPattern = regexp.MustCompile(`^[a-zA-Z0-9_-]{1,64}$`)

func (q ThreadQuestion) Validate() error {
	if !questionIDPattern.MatchString(q.ID) {
		return errors.New("question id must contain 1–64 letters, numbers, underscores or hyphens")
	}
	if q.Question == "" || strings.TrimSpace(q.Question) != q.Question || !utf8.ValidString(q.Question) || utf8.RuneCountInString(q.Question) > 512 || strings.ContainsRune(q.Question, 0) {
		return errors.New("question must contain 1–512 characters")
	}
	if len(q.Options) > 8 {
		return errors.New("a question can have up to eight suggested answers")
	}
	seen := make(map[string]bool, len(q.Options))
	for _, option := range q.Options {
		if option == "" || strings.TrimSpace(option) != option || !utf8.ValidString(option) || utf8.RuneCountInString(option) > 128 || strings.ContainsRune(option, 0) || seen[option] {
			return errors.New("suggested answers must be distinct and contain 1–128 characters")
		}
		seen[option] = true
	}
	return nil
}

type ThreadQuestionRequest struct {
	ThreadID  string            `json:"thread_id"`
	RunID     string            `json:"run_id"`
	RequestID string            `json:"request_id"`
	Turn      int               `json:"turn"`
	Questions []ThreadQuestion  `json:"questions"`
	Answers   map[string]string `json:"answers,omitempty"`
}

type ThreadQuestionReply struct {
	RequestID string            `json:"request_id"`
	Answers   map[string]string `json:"answers"`
}

func (q ThreadQuestionRequest) ReplyContent(reply ThreadQuestionReply) (string, error) {
	if reply.RequestID != q.RequestID || len(q.Questions) == 0 || len(reply.Answers) != len(q.Questions) {
		return "", errors.New("reply must answer exactly the questions in the original request")
	}
	var text strings.Builder
	for i, question := range q.Questions {
		answer, ok := reply.Answers[question.ID]
		if !ok || answer == "" || strings.TrimSpace(answer) != answer || strings.ContainsRune(answer, 0) || !utf8.ValidString(answer) {
			return "", errors.New("each requested question needs an answer")
		}
		if i > 0 {
			text.WriteString("\n\n")
		}
		text.WriteString(question.Question)
		text.WriteByte('\n')
		text.WriteString(answer)
	}
	return NormalizeOperatorSteeringContent(text.String())
}

func (q ThreadQuestionRequest) ReplyOperationKey() string { return "question-" + q.RequestID }

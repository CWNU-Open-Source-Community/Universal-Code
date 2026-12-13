package application

import (
	"context"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/redact"
)

type threadQuestionReader interface {
	GetThreadQuestionRequest(context.Context, string, string) (domain.ThreadQuestionRequest, error)
}

func (s *ThreadTurnService) prepareQuestionReply(ctx context.Context, request *ExecuteThreadTurnRequest) error {
	if s == nil || s.threads == nil {
		return apperror.New(apperror.CodeFailedPrecondition, "Thread question replies are unavailable")
	}
	reader, ok := s.threads.store.(threadQuestionReader)
	if !ok {
		return apperror.New(apperror.CodeFailedPrecondition, "Thread question replies are unavailable")
	}
	if request.Content != "" || len(request.Files)+len(request.Images)+len(request.Attachments)+len(request.MCPReferences) != 0 {
		return apperror.New(apperror.CodeInvalidArgument, "a structured question reply contains only its original request id and answers")
	}
	group, err := reader.GetThreadQuestionRequest(ctx, request.ThreadID, request.QuestionReply.RequestID)
	if err != nil {
		return err
	}
	if request.OperationKey != group.ReplyOperationKey() {
		return apperror.New(apperror.CodeInvalidArgument, "retry a question reply with its original operation key")
	}
	answers := make(map[string]string, len(request.QuestionReply.Answers))
	for id, answer := range request.QuestionReply.Answers {
		answers[id] = strings.TrimSpace(redact.String(answer))
	}
	request.QuestionReply = &domain.ThreadQuestionReply{RequestID: group.RequestID, Answers: answers}
	request.Content, err = group.ReplyContent(*request.QuestionReply)
	if err != nil {
		return apperror.Wrap(apperror.CodeInvalidArgument, "invalid question reply", err)
	}
	return nil
}

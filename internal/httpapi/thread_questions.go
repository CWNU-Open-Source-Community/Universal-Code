package httpapi

import (
	"context"
	"net/http"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func (a *API) threadQuestions(r *http.Request, threadID, requestID string) (any, *Page, error) {
	reader, ok := a.store.(interface {
		ListPendingThreadQuestions(context.Context, string) ([]domain.ThreadQuestionRequest, error)
		GetThreadQuestionRequest(context.Context, string, string) (domain.ThreadQuestionRequest, error)
	})
	if !ok {
		return nil, nil, apperror.New(apperror.CodeNotFound, "Thread questions are unavailable")
	}
	if _, err := a.store.GetThread(r.Context(), threadID); err != nil {
		return nil, nil, err
	}
	if requestID != "" {
		group, err := reader.GetThreadQuestionRequest(r.Context(), threadID, requestID)
		return group, nil, err
	}
	items, err := reader.ListPendingThreadQuestions(r.Context(), threadID)
	return items, nil, err
}

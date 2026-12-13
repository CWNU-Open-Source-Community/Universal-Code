package application_test

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestAskUserParallelQuestionsResumeWithBoundAnswers(t *testing.T) {
	ctx := t.Context()
	st, run, provider, turns := newThreadPlanFixture(t,
		toolBatchResponse(
			llm.ToolCall{ID: "export", Name: "ask_user", Arguments: json.RawMessage(`{"id":"format","question":"导出格式？","options":["PDF","PNG"]}`)},
			llm.ToolCall{ID: "name", Name: "ask_user", Arguments: json.RawMessage(`{"id":"title","question":"文件名？"}`)},
			llm.ToolCall{ID: "archive", Name: "ask_user", Arguments: json.RawMessage(`{"id":"archive_title","question":"文件名？"}`)}),
		textResponse(rootActionResponse(domain.RootActionWait, "请确认导出格式和文件名。", "", "user answer required")),
		textResponse(rootActionResponse(domain.RootActionWait, "已根据答复拟定计划。", "", "operator plan review")))
	threadID := domain.InitialThreadID(run.ID)
	sendThreadPlanInput(t, turns, run, "ask-export-questions", "请确认导出要求。")
	calls := provider.Requests()
	var offered bool
	for _, tool := range calls[0].Tools {
		offered = offered || tool.Name == "ask_user"
	}
	if !offered || len(calls) != 2 || len(calls[1].Tools) != 0 {
		t.Fatalf("ask_user was not offered or did not stop at the question boundary: offered=%v calls=%d", offered, len(calls))
	}
	pending, err := st.ListPendingThreadQuestions(ctx, threadID)
	if err != nil || len(pending) != 1 || len(pending[0].Questions) != 3 || pending[0].Questions[0].Options[1] != "PNG" {
		t.Fatalf("persisted question form: %+v %v", pending, err)
	}
	group := pending[0]
	request := application.ExecuteThreadTurnRequest{Version: domain.ThreadMessageProtocolVersion, ThreadID: threadID,
		OperationKey: group.ReplyOperationKey(), RequestedBy: "http_thread_operator",
		QuestionReply: &domain.ThreadQuestionReply{RequestID: group.RequestID, Answers: map[string]string{"format": "PNG"}}}
	reopened := newThreadPlanTurns(st, provider)
	if _, err := reopened.Execute(ctx, request); apperror.CodeOf(err) != apperror.CodeInvalidArgument {
		t.Fatalf("partial reply should leave the form pending: %v", err)
	}
	request.QuestionReply.Answers["title"] = "年度报告"
	request.QuestionReply.Answers["archive_title"] = "归档副本"
	wrongThread := request
	wrongThread.ThreadID = "unrelated-thread"
	if _, err := reopened.Execute(ctx, wrongThread); apperror.CodeOf(err) != apperror.CodeNotFound {
		t.Fatalf("accepted a reply for the wrong thread: %v", err)
	}
	result, err := reopened.Execute(ctx, request)
	if err != nil || !result.ModelCalled || result.Submission.Message.Status != domain.OperatorSteeringCommitted {
		t.Fatalf("question reply did not continue the chat: %+v %v", result, err)
	}
	const replyContent = "导出格式？\nPNG\n\n文件名？\n年度报告\n\n文件名？\n归档副本"
	if result.Submission.Message.Content != replyContent {
		t.Fatalf("visible reply: %q", result.Submission.Message.Content)
	}
	calls = provider.Requests()
	seen := false
	for _, message := range calls[len(calls)-1].Messages {
		if strings.Contains(message.Content, replyContent) {
			seen = true
		}
	}
	if !seen {
		t.Fatal("continuation did not receive the questions and matching answers")
	}
	if pending, err = st.ListPendingThreadQuestions(ctx, threadID); err != nil || len(pending) != 0 {
		t.Fatalf("answered questions remained pending: %+v %v", pending, err)
	}
	saved, err := st.GetThreadQuestionRequest(ctx, threadID, group.RequestID)
	if err != nil || saved.Answers["format"] != "PNG" || saved.Answers["title"] != "年度报告" || saved.Answers["archive_title"] != "归档副本" {
		t.Fatalf("original request lost its answer: %+v %v", saved, err)
	}
	again, err := newThreadPlanTurns(st, provider).Execute(ctx, request)
	if err != nil || !again.Replayed || again.Submission.Message.ID != result.Submission.Message.ID || len(provider.Requests()) != len(calls) {
		t.Fatalf("replaying a received answer started more work: %+v %v", again, err)
	}
	request.QuestionReply.Answers["format"] = "PDF"
	if _, err := reopened.Execute(ctx, request); apperror.CodeOf(err) != apperror.CodeConflict {
		t.Fatalf("second answer overwrote the first: %v", err)
	}
}

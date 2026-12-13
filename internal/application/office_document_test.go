package application_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"image/png"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/apperror"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/events"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/httpapi"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/store"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/threadtranscript"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

func TestOfficeDocumentChatDelivery(t *testing.T) {
	if os.Getenv("UNIVERSAL_CODE_TEST_OFFICE") != "1" {
		t.Skip("requires the optional Office engine")
	}
	ctx := t.Context()
	st, run, root, input := toolBoundaryFixture(t, domain.Budget{MaxTurns: 8, MaxToolCalls: 16})
	const workspaceID = "ws-tool-boundary"
	book, err := os.ReadFile("testdata/office-budget.xlsx")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "budget.xlsx"), book, 0600); err != nil {
		t.Fatal(err)
	}
	const mime = "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	uploaded, err := st.SaveWorkspaceFileAttachment(ctx, workspaceID, "office-input-upload", mime, "uploaded.xlsx", book)
	if err != nil {
		t.Fatal(err)
	}
	unbound, err := st.SaveWorkspaceFileAttachment(ctx, workspaceID, "office-unsent-upload", mime, "unsent.xlsx", book)
	if err != nil {
		t.Fatal(err)
	}
	input.Content = "Convert the project workbook to PDF. Recalculate the uploaded workbook and inspect the first two cells."
	input.Attachments = []domain.FileAttachmentReference{{ID: uploaded.ID, WorkspaceID: workspaceID, SHA256: uploaded.SHA256, ByteSize: uploaded.ByteSize}}
	provider := &imageBoundaryProvider{}
	provider.respond = func(_ context.Context, request llm.ChatRequest, index int) (*llm.ChatResponse, error) {
		switch index {
		case 1:
			if hasToolSpec(request, "office_document") || !hasToolSpec(request, "skill_read") {
				return nil, errors.New("Office must first be discovered by skill_read")
			}
			return toolBatchResponse(builtinReadCall(t, "office", "read-office")), nil
		case 2:
			if !hasToolSpec(request, "office_document") {
				return nil, errors.New("reading office did not expose office_document")
			}
			return toolBatchResponse(
				llm.ToolCall{ID: "convert", Name: "office_document", Arguments: json.RawMessage(`{"action":"convert","path":"budget.xlsx","format":"pdf"}`)},
				llm.ToolCall{ID: "recalculate", Name: "office_document", Arguments: json.RawMessage(fmt.Sprintf(`{"action":"recalculate","attachment_id":%q}`, uploaded.ID))},
			), nil
		case 3:
			workbookID := ""
			for _, message := range request.Messages {
				for _, result := range message.ToolResults {
					var env struct{ Tool, Status, Stdout string }
					var doc domain.OfficeDocumentResult
					if json.Unmarshal([]byte(result.Content), &env) != nil || env.Tool != "office_document" {
						continue
					}
					if env.Status != "completed" {
						return nil, fmt.Errorf("Office transformation failed: %s", result.Content)
					}
					if json.Unmarshal([]byte(env.Stdout), &doc) == nil && doc.File != nil && doc.File.MIMEType == mime {
						workbookID = doc.File.ID
					}
				}
			}
			if workbookID == "" {
				return nil, errors.New("model did not receive a recalculated workbook attachment")
			}
			return toolBatchResponse(
				llm.ToolCall{ID: "render", Name: "office_document", Arguments: json.RawMessage(fmt.Sprintf(`{"action":"render","attachment_id":%q,"sheet":"Budget","range":"A1:B1"}`, workbookID))},
				llm.ToolCall{ID: "unsent", Name: "office_document", Arguments: json.RawMessage(fmt.Sprintf(`{"action":"convert","attachment_id":%q,"format":"pdf"}`, unbound.ID))},
			), nil
		case 4:
			for _, m := range request.Messages {
				if strings.Contains(m.Content, `"source_kind":"office_page"`) && strings.Contains(m.Content, `"pixels_supplied":true`) && len(m.Images) == 1 {
					if cfg, err := png.DecodeConfig(bytes.NewReader(m.Images[0].Data)); err != nil || cfg.Width < 2 || cfg.Height < 2 {
						return nil, fmt.Errorf("model image: %v %v", cfg, err)
					}
					return textResponse(rootActionResponse(domain.RootActionFinish, "The documents and the page are ready.", "done", "")), nil
				}
			}
			return nil, errors.New("visual model did not receive the saved Office page")
		}
		return nil, fmt.Errorf("unexpected model request %d", index)
	}
	if _, err := toolBoundaryService(st, st, provider).Execute(ctx, input); err != nil {
		t.Fatal(err)
	}
	sources, err := st.ListThreadTranscriptSourceBefore(ctx, input.ThreadID, 0, 0, 101)
	if err != nil {
		t.Fatal(err)
	}
	items, err := threadtranscript.Build(input.ThreadID, sources)
	if err != nil {
		t.Fatal(err)
	}
	const readToken = "office-document-download-read-token-0001"
	api, err := httpapi.New(st, httpapi.Config{AccessToken: readToken})
	if err != nil {
		t.Fatal(err)
	}
	outputs := make(map[string]bool)
	resultEvents := make(map[string]bool)
	for _, source := range sources {
		if source.Event != nil && source.Event.Type == events.SupervisorToolResultEvent && source.Event.Source == "run_supervisor" {
			resultEvents[source.Event.EventID] = true
		}
	}
	var failed int
	var pdf domain.WorkspaceFileAttachment
	for _, item := range items {
		if item.ToolName != "office_document" || item.DurableCallID == "" {
			continue
		}
		if !resultEvents[item.ID] {
			if item.OfficeFile != nil || item.OfficeImage != nil {
				t.Fatal("Office attachment repeated on an execution lifecycle event")
			}
			continue
		}
		if item.Status != "completed" {
			if item.Stage != threadtranscript.StageBlocked || (item.Status != "failed" && item.Status != "denied") || item.OfficeImage != nil || item.OfficeFile != nil {
				t.Fatalf("unexpected rejected attachment result: %+v", item)
			}
			failed++
			continue
		}
		if item.Stage != threadtranscript.StageResult || item.RunID != run.ID || item.Type != threadtranscript.TypeDelivery {
			t.Fatalf("wrong delivery turn: %+v", item)
		}
		if item.OfficeImage != nil {
			_, image, err := st.GetWorkspaceImage(ctx, workspaceID, item.OfficeImage.ID)
			cfg, pngErr := png.DecodeConfig(bytes.NewReader(image))
			if err != nil || pngErr != nil || cfg.Width != item.OfficeImage.Width {
				t.Fatalf("saved page: %v %v", err, pngErr)
			}
			outputs[item.OfficeImage.Name] = true
			continue
		}
		f := item.OfficeFile
		if f == nil {
			t.Fatalf("Office result is missing from transcript: %+v", item)
		}
		req := httptest.NewRequest(http.MethodGet, "http://127.0.0.1:8765/api/v1/workspaces/"+workspaceID+"/file-attachments/"+f.ID+"/content", nil)
		req.RemoteAddr = "127.0.0.1:45000"
		req.Header.Set("Authorization", "Bearer "+readToken)
		resp := httptest.NewRecorder()
		api.ServeHTTP(resp, req)
		if resp.Code != http.StatusOK || resp.Header().Get("X-Universal-Code-Content-SHA256") != f.SHA256 || !strings.HasPrefix(resp.Header().Get("Content-Disposition"), "attachment;") {
			t.Fatalf("download %s: %d %v", f.Name, resp.Code, resp.Header())
		}
		data := resp.Body.Bytes()
		switch f.Name {
		case "budget.pdf":
			pdf = *f
			if !bytes.HasPrefix(data, []byte("%PDF-")) {
				t.Fatal("downloaded file is not a PDF")
			}
		case "uploaded.xlsx":
			z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
			if err != nil {
				t.Fatal(err)
			}
			sheet, err := z.Open("xl/worksheets/sheet1.xml")
			if err != nil {
				t.Fatal(err)
			}
			var worksheet struct {
				Cells []struct {
					Address string `xml:"r,attr"`
					Value   string `xml:"v"`
				} `xml:"sheetData>row>c"`
			}
			err = xml.NewDecoder(sheet).Decode(&worksheet)
			sheet.Close()
			if err != nil {
				t.Fatal(err)
			}
			values := make(map[string]string)
			for _, cell := range worksheet.Cells {
				values[cell.Address] = cell.Value
			}
			for address, expected := range map[string]float64{"D5": 42, "D11": 1110} {
				value, err := strconv.ParseFloat(values[address], 64)
				if err != nil || value != expected {
					t.Fatalf("recalculated %s = %q, want %g", address, values[address], expected)
				}
			}
		default:
			t.Fatalf("unexpected delivery %q", f.Name)
		}
		outputs[f.Name] = true
	}
	if len(outputs) != 3 || !outputs["budget.pdf"] || !outputs["uploaded.xlsx"] || !outputs["uploaded-p1.png"] || failed != 1 {
		t.Fatalf("saved outputs=%v, unsent attachment rejections=%d", outputs, failed)
	}
	testOfficeDocumentReopen(t, st, run, pdf, uploaded)
}

func testOfficeDocumentReopen(t *testing.T, st *store.SQLiteStore, run domain.Run, pdf, uploaded domain.WorkspaceFileAttachment) {
	t.Helper()
	ctx := t.Context()
	threadID := domain.InitialThreadID(run.ID)
	reopen := func(t *testing.T, threadID, key string, file domain.WorkspaceFileAttachment) (application.SubmitThreadMessageResult, domain.SupervisorToolCall) {
		t.Helper()
		p := &scriptedToolProvider{responses: []*llm.ChatResponse{
			toolBatchResponse(builtinReadCall(t, "office", "read-office")),
			toolResponse("render-page", "office_document", fmt.Sprintf(`{"action":"render","attachment_id":%q,"page":1}`, file.ID)),
			textResponse(rootActionResponse(domain.RootActionFinish, "Preview request processed.", "done", "")),
		}}
		result, err := toolBoundaryService(st, st, p).Execute(ctx, application.ExecuteThreadTurnRequest{
			Version: domain.ThreadMessageProtocolVersion, ThreadID: threadID, Content: "Preview the first page of " + file.Name,
			OperationKey: key, RequestedBy: "test_operator",
		})
		if err != nil {
			t.Fatal(err)
		}
		for _, call := range historyRecallCalls(t, st, result.Submission.Run.ID) {
			var input toolgateway.OfficeDocumentPayload
			if call.ToolName == "office_document" && json.Unmarshal([]byte(call.PayloadJSON), &input) == nil && input.AttachmentID == file.ID {
				return result.Submission, call
			}
		}
		t.Fatal("missing Office preview call")
		return application.SubmitThreadMessageResult{}, domain.SupervisorToolCall{}
	}
	checkPage := func(t *testing.T, call domain.SupervisorToolCall, sourceID, workspaceID string) {
		t.Helper()
		doc, ok := toolgateway.OfficeDocumentReceipt(call)
		if !ok || doc.Source != sourceID || doc.Image == nil || doc.Image.WorkspaceID != workspaceID {
			t.Fatalf("preview=%s error=%s", call.Status, call.ErrorCode)
		}
		_, page, err := st.GetWorkspaceImage(ctx, workspaceID, doc.Image.ID)
		cfg, decodeErr := png.DecodeConfig(bytes.NewReader(page))
		if err != nil || decodeErr != nil || cfg.Width != doc.Image.Width || cfg.Height != doc.Image.Height {
			t.Fatalf("reopened page: %v %v", err, decodeErr)
		}
	}
	runs := application.NewRunService(st)
	t.Run("reopen PDF in successor and after moving the chat", func(t *testing.T) {
		if _, err := runs.Cancel(ctx, run.ID); err != nil {
			t.Fatal(err)
		}
		submission, call := reopen(t, threadID, "preview-delivered-pdf", pdf)
		if !submission.SuccessorCreated || submission.PredecessorRunID != run.ID {
			t.Fatal("preview did not create a successor")
		}
		checkPage(t, call, pdf.ID, pdf.WorkspaceID)
		projectMoveTarget(t, st)
		moved, err := moveProject(t, st, submission.Run, "move-chat-with-office-files")
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range []domain.WorkspaceFileAttachment{pdf, uploaded} {
			submission, call := reopen(t, threadID, "moved-preview-"+file.ID, file)
			if submission.Run.ID != moved.Thread.LastRunID {
				t.Fatal("preview did not use the project move's successor")
			}
			checkPage(t, call, file.ID, moved.Thread.WorkspaceID)
		}
	})
	t.Run("reject PDF in another chat in the same workspace", func(t *testing.T) {
		_, other, err := runs.Create(ctx, application.CreateRunRequest{
			Goal: "Inspect a document", Profile: "code", Surface: "code", Phase: "deliver",
			WorkspaceID: pdf.WorkspaceID, ModelRoute: run.Config.ModelRoute, Interactive: true, Budget: run.Budget,
		})
		if err != nil {
			t.Fatal(err)
		}
		_, call := reopen(t, domain.InitialThreadID(other.ID), "preview-unrelated-pdf", pdf)
		if call.Status != domain.SupervisorToolFailed || call.ErrorCode != string(apperror.CodeNotFound) {
			t.Fatalf("foreign file preview=%s error=%s", call.Status, call.ErrorCode)
		}
	})
}

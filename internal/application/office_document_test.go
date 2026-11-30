package application_test

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"image/png"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"cyberagent-workbench/internal/domain"
	"cyberagent-workbench/internal/httpapi"
	"cyberagent-workbench/internal/llm"
	"cyberagent-workbench/internal/threadtranscript"
)

func TestOfficeDocumentChatDelivery(t *testing.T) {
	if os.Getenv("CYBERAGENT_TEST_OFFICE") != "1" {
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
	var failed int
	for _, item := range items {
		if item.ToolName != "office_document" || item.Stage != threadtranscript.StageResult || item.DurableCallID == "" {
			continue
		}
		if item.Status != "completed" {
			failed++
			continue
		}
		if item.RunID != run.ID || item.Type != threadtranscript.TypeDelivery {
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
		req := httptest.NewRequest(http.MethodGet, "/api/v1/workspaces/"+workspaceID+"/file-attachments/"+f.ID+"/content", nil)
		req.Header.Set("Authorization", "Bearer "+readToken)
		resp := httptest.NewRecorder()
		api.ServeHTTP(resp, req)
		if resp.Code != http.StatusOK || resp.Header().Get("X-Cyberagent-Content-SHA256") != f.SHA256 || !strings.HasPrefix(resp.Header().Get("Content-Disposition"), "attachment;") {
			t.Fatalf("download %s: %d %v", f.Name, resp.Code, resp.Header())
		}
		data := resp.Body.Bytes()
		switch f.Name {
		case "budget.pdf":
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
			body, err := io.ReadAll(sheet)
			sheet.Close()
			if err != nil || !bytes.Contains(body, []byte("<v>42</v>")) {
				t.Fatalf("recalculated workbook lacks the new cached value: %v", err)
			}
		default:
			t.Fatalf("unexpected delivery %q", f.Name)
		}
		outputs[f.Name] = true
	}
	if len(outputs) != 3 || !outputs["budget.pdf"] || !outputs["uploaded.xlsx"] || !outputs["uploaded-p1.png"] || failed != 1 {
		t.Fatalf("saved outputs=%v, unsent attachment rejections=%d", outputs, failed)
	}
}

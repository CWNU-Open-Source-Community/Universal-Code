package toolgateway

import (
	"encoding/json"
	"errors"
	"slices"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

const OfficeDocumentTool ToolName = "office_document"

var officeDocumentDefinition = ToolDefinition{
	Name: OfficeDocumentTool, Class: ClassWorkspaceRead, Approval: ApprovalAutomatic,
	Description: "Render a document page as PNG, convert a document, or recalculate spreadsheet formulas. Supply exactly one input: a relative workspace path or an attachment_id from this conversation. Results are saved as downloadable chat files. Vision-capable models receive rendered page pixels.",
	InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"required":["action"],"properties":{"action":{"enum":["render","convert","recalculate"]},"path":{"type":"string","maxLength":512},"attachment_id":{"type":"string","maxLength":256},"format":{"enum":["png","pdf","docx","odt","txt","xlsx","ods","csv","pptx","odp"]},"page":{"type":"integer","minimum":1},"sheet":{"type":"string","maxLength":128},"range":{"type":"string","maxLength":64}}}`),
}

type OfficeDocumentPayload struct {
	Action       string `json:"action"`
	Path         string `json:"path,omitempty"`
	AttachmentID string `json:"attachment_id,omitempty"`
	Format       string `json:"format,omitempty"`
	Page         int    `json:"page,omitempty"`
	Sheet        string `json:"sheet,omitempty"`
	Range        string `json:"range,omitempty"`
}

func (p OfficeDocumentPayload) Source() string {
	if p.Path != "" {
		return p.Path
	}
	return p.AttachmentID
}

// OfficeDocumentReceipt returns only a completed, root-authorized output. It is
// shared by the conversation transcript and the model's image projection.
func OfficeDocumentReceipt(call domain.SupervisorToolCall) (domain.OfficeDocumentResult, bool) {
	var output domain.OfficeDocumentResult
	var input OfficeDocumentPayload
	var envelope struct {
		Version, Tool, Status, Code, Stdout string
		Truncated                           bool
		Metadata                            map[string]string
	}
	authority, err := DecodeAgentCodeCallAuthority(json.RawMessage(call.AuthorityJSON))
	if call.ToolName != string(OfficeDocumentTool) || call.Status != domain.SupervisorToolCompleted || err != nil || authority.Worker != nil ||
		json.Unmarshal([]byte(call.PayloadJSON), &input) != nil || json.Unmarshal([]byte(call.ResultJSON), &envelope) != nil ||
		envelope.Version != "supervisor_tool_result.v1" || envelope.Tool != call.ToolName || envelope.Status != "completed" || envelope.Code != "" || envelope.Truncated ||
		json.Unmarshal([]byte(envelope.Stdout), &output) != nil || output.Version != "office_document_result.v1" || input.Source() == "" || output.Source != input.Source() ||
		output.RootFingerprint != authority.RootFingerprint || output.RootFingerprint != envelope.Metadata["root_fingerprint"] || output.FileWorkspaceID != envelope.Metadata["workspace_id"] {
		return domain.OfficeDocumentResult{}, false
	}
	if input.Action == "render" && output.Image != nil && output.File == nil {
		i := output.Image
		return output, i.WorkspaceID == authority.WorkspaceID && i.MIMEType == "image/png" && i.Width > 0 && i.Height > 0 && i.ByteSize > 0 &&
			domain.ValidateThreadMessageImages([]domain.ImageReference{{ID: i.ID, SHA256: i.SHA256}}) == nil
	}
	if (input.Action == "convert" || input.Action == "recalculate") && output.File != nil && output.Image == nil {
		f := output.File
		return output, f.WorkspaceID == authority.WorkspaceID && domain.ValidateThreadMessageAttachments([]domain.FileAttachmentReference{
			{ID: f.ID, WorkspaceID: f.WorkspaceID, SHA256: f.SHA256, ByteSize: f.ByteSize}}) == nil
	}
	return domain.OfficeDocumentResult{}, false
}

func normalizeOfficeDocument(payload json.RawMessage) (json.RawMessage, error) {
	var p OfficeDocumentPayload
	if err := decodeStrictAgentCodePayload(payload, &p); err != nil {
		return nil, err
	}
	if (p.Path == "") == (p.AttachmentID == "") || p.Path != "" && !validAgentCodePathArgument(p.Path, maxAgentCodePathRunes, false) ||
		p.AttachmentID != "" && !validAgentCodeIdentity(p.AttachmentID) || !validAgentCodeText(p.Sheet, 128, true) || !validAgentCodeText(p.Range, 64, true) {
		return nil, errors.New("office_document requires one workspace path or one chat attachment id")
	}
	switch p.Action {
	case "render":
		if (p.Format != "" && p.Format != "png") || p.Page < 0 {
			return nil, errors.New("render takes a one-based page number and produces PNG")
		}
		if p.Page == 0 {
			p.Page = 1
		}
		p.Format = "png"
	case "convert":
		if !slices.Contains([]string{"pdf", "docx", "odt", "txt", "xlsx", "ods", "csv", "pptx", "odp"}, p.Format) || p.Page != 0 || p.Range != "" || p.Sheet != "" && p.Format != "csv" {
			return nil, errors.New("convert requires a supported output format; sheet applies to CSV")
		}
	case "recalculate":
		if p.Format == "" {
			p.Format = "xlsx"
		}
		if (p.Format != "xlsx" && p.Format != "ods") || p.Page != 0 || p.Sheet != "" || p.Range != "" {
			return nil, errors.New("recalculate produces an XLSX or ODS workbook")
		}
	default:
		return nil, errors.New("unknown Office action")
	}
	return marshalAgentCodePayload(p)
}

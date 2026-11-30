//go:build workbenchjourney

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"cyberagent-workbench/internal/domain"
	"cyberagent-workbench/internal/skills"
	"cyberagent-workbench/internal/toolgateway"
)

var officeJourneyInput = regexp.MustCompile(`attachment-[a-f0-9]{64}`)

func officeJourneyResponse(history string, results []contentBlock,
	tool func(string, any) (contentBlock, error), text func(any) (contentBlock, error)) (contentBlock, error) {
	answered := strings.Contains(history, "[format] 交付格式")
	var asked, read, converted, rendered bool
	for _, result := range results {
		var encoded string
		var receipt struct{ Tool, Stdout string }
		if json.Unmarshal(result.Content, &encoded) != nil || json.Unmarshal([]byte(encoded), &receipt) != nil {
			continue
		}
		if result.IsError {
			return contentBlock{}, fmt.Errorf("Office journey tool %s: %s", receipt.Tool, encoded)
		}
		switch receipt.Tool {
		case "ask_user":
			asked = true
		case "skill_read":
			read = true
		case "office_document":
			var doc domain.OfficeDocumentResult
			if err := json.Unmarshal([]byte(receipt.Stdout), &doc); err != nil {
				return contentBlock{}, err
			}
			converted = converted || doc.File != nil
			rendered = rendered || doc.Image != nil
		}
	}
	if !answered {
		if asked {
			return text(map[string]string{"version": "root_lifecycle.v1", "action": "wait", "message": "请选择交付格式。", "reason": "等待确认工作簿的交付格式"})
		}
		return tool("ask_user", map[string]any{"id": "format", "question": "交付格式？", "options": []string{"PDF", "XLSX"}})
	}
	if !read {
		registry, err := skills.BuiltinRegistry()
		if err != nil {
			return contentBlock{}, err
		}
		m, _ := registry.Get("office")
		return tool("skill_read", toolgateway.SkillReadRequest{Name: m.Name, Version: m.Version, ContentSHA256: m.ContentSHA256})
	}
	id := officeJourneyInput.FindString(history)
	if id == "" {
		return contentBlock{}, errors.New("the model has no uploaded Office input")
	}
	if !converted {
		return tool("office_document", map[string]any{"action": "convert", "attachment_id": id, "format": "pdf"})
	}
	if !rendered {
		return tool("office_document", map[string]any{"action": "render", "attachment_id": id, "page": 1})
	}
	return text(map[string]string{"version": "root_lifecycle.v1", "action": "finish", "message": "预算表已导出为 PDF，第一页可在对话中预览。", "summary": "已交付 PDF 和首页预览"})
}

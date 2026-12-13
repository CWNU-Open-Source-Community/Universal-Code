//go:build workbenchjourney

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"regexp"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/officetools"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/skills"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/toolgateway"
)

var officeJourneyInput = regexp.MustCompile(`attachment-[a-f0-9]{64}`)

func init() {
	officeJourney = &journeyScenario{
		prompt:   "请先确认交付格式，再转换部门预算并展示首页",
		prepare:  prepareOfficeJourney,
		response: officeJourneyResponse,
	}
}

func prepareOfficeJourney() error {
	if os.Getenv("UNIVERSAL_CODE_TEST_OFFICE") != "1" {
		return nil
	}
	// Resolve the installed engine before the journey switches to its disposable home.
	dir, err := officetools.DefaultDirectory()
	if err != nil {
		return err
	}
	return os.Setenv("UNIVERSAL_CODE_OFFICE_RUNTIME", dir)
}

func officeJourneyResponse(history string, results []contentBlock,
	tool func(string, any) (contentBlock, error), text func(any) (contentBlock, error)) (contentBlock, error) {
	_, answer, answered := strings.Cut(history, `交付格式？\n`)
	var asked, read, converted, rendered bool
	var recalculated string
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
			if doc.File != nil {
				switch doc.File.MIMEType {
				case "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet":
					recalculated = doc.File.ID
				case "application/pdf":
					converted = true
				}
			}
			rendered = rendered || doc.Image != nil
		}
	}
	if !answered {
		if asked {
			return text(map[string]string{"version": "root_lifecycle.v1", "action": "wait", "message": "请选择交付格式。", "reason": "等待确认工作簿的交付格式"})
		}
		return tool("ask_user", map[string]any{"id": "format", "question": "交付格式？", "options": []string{"PDF", "XLSX"}})
	}
	if strings.HasPrefix(answer, "保留原文件，无需转换或预览。") {
		return text(map[string]string{"version": "root_lifecycle.v1", "action": "finish", "message": "已保留原工作簿。", "summary": "按用户选择保留原文件"})
	}
	if !read {
		registry, err := skills.BuiltinRegistry()
		if err != nil {
			return contentBlock{}, err
		}
		m, _ := registry.Get("office")
		return tool("skill_read", toolgateway.SkillReadRequest{Name: m.Name, Version: m.Version, ContentSHA256: m.ContentSHA256})
	}
	if recalculated == "" {
		id := officeJourneyInput.FindString(history)
		if id == "" {
			return contentBlock{}, errors.New("the model has no uploaded Office input")
		}
		return tool("office_document", map[string]any{"action": "recalculate", "attachment_id": id})
	}
	if strings.HasPrefix(answer, "PDF") && !converted {
		return tool("office_document", map[string]any{"action": "convert", "attachment_id": recalculated, "format": "pdf"})
	}
	if !rendered {
		return tool("office_document", map[string]any{"action": "render", "attachment_id": recalculated, "page": 1})
	}
	if strings.HasPrefix(answer, "XLSX") {
		return text(map[string]string{"version": "root_lifecycle.v1", "action": "finish", "message": "预算工作簿已重算，第一页可在对话中预览。", "summary": "已交付工作簿和首页预览"})
	}
	return text(map[string]string{"version": "root_lifecycle.v1", "action": "finish", "message": "预算表已导出为 PDF，第一页可在对话中预览。", "summary": "已交付 PDF 和首页预览"})
}

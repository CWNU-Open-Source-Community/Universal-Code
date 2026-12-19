package application

import (
	"strings"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

func TestSupervisorBrowserDeliveryGuidanceFollowsCurrentCapabilities(t *testing.T) {
	request := llm.ChatRequest{Tools: []llm.ToolSpec{{Name: "browser_navigate"}}}
	for _, enabled := range []bool{true, false} {
		msg := supervisorToolExposureRequest(request, supervisorToolExposureContext{agentBrowserDelivery: enabled}, 0).Messages[0]
		for _, phrase := range []string{
			"workspace_preview", "workspace_path and viewport", "requested inner CSS dimensions", "shared_current url",
			"requested sizes only", "avoid repeating successful checks", "Never start a temporary service or reuse a preview URL",
			"offline preview blocks sibling files and remote assets", "authorized single-file edits", "embed images as data URLs",
			"layout.images.broken, pending and limited", "Pending or limited results leave image checks incomplete",
			"parsed counts successfully checked attributes", "unparsed list means no detected error in that sample",
			"not XML validation", "Repeating source reads cannot reveal pixels or browser state",
			"give key groups meaningful IDs", "requested relative positions", "layout.svg_groups.boxes",
			"same viewport CSS coordinates", "Path counts cannot verify placement", "cannot prove pixel contact or occlusion",
			"use existing evidence and report the gap", "Prioritize requested content and interactions",
			"usable without native fullscreen", "Reserve a call for delivery", "use present if offered for the final deliverable paths",
			"static pages without configured project tests", "prioritize browser checks", "do not retry unavailable tests",
			"authorized project service use url and service_job_id",
			"layout.animations", "running and paused", "CSS or Web Animations should be playing but running=0",
			"zero_rate overlaps playState counts", "Running at zero speed does not advance",
			"dispatched=true but state is unchanged", "event handlers, input filters, state updates and animation bindings before clicking again",
			"duration, reduced motion and required @keyframes", "css_named_without_keyframes",
			"fix confirmed issues before repeating a snapshot", "cannot verify canvas, SVG SMIL or scripted frame loops",
			"unitless angles in SVG transform attributes", "parent group", "child group", "layout.svg_parse hints",
			"layout.animations.svg_transform_overlaps", "keyframes may override the same element's transform", "Verify placement before editing",
			"observed CSS viewport", "image_width", "image_height", "navigated=true", "pixels_supplied=true",
			"above/below", "text_truncated", "focused=true", "outcome_unknown", "untested sizes",
		} {
			if strings.Contains(msg.Content, phrase) != enabled {
				t.Fatalf("guidance %q when agent browser delivery=%t: %s", phrase, enabled, msg.Content)
			}
		}
	}
}

func TestSupervisorBrowserDeliveryGuidanceAdaptsToTextOnlyModel(t *testing.T) {
	request := llm.ChatRequest{Tools: []llm.ToolSpec{{Name: "browser_navigate"}}}
	for _, textOnly := range []bool{false, true} {
		current := supervisorToolExposureContext{agentBrowserDelivery: true, browserTextOnly: textOnly}
		msg := supervisorToolExposureRequest(request, current, 0).Messages[0].Content
		for _, phrase := range []string{
			"receives no image pixels", "browser_snapshot text, geometry, layout.animations, layout.images, layout.svg_parse and layout.svg_groups",
			"browser_screenshot only when the user explicitly requests a screenshot",
			"Never try to read a screenshot path with workspace_view_image or another tool",
			"never claim to have inspected pixels",
		} {
			if strings.Contains(msg, phrase) != textOnly {
				t.Fatalf("text-only guidance %q with textOnly=%t", phrase, textOnly)
			}
		}
		for _, phrase := range []string{"For visual checks request browser_screenshot", "pixels_supplied=true", "image_width", "image_height"} {
			if strings.Contains(msg, phrase) == textOnly {
				t.Fatalf("image guidance %q with textOnly=%t", phrase, textOnly)
			}
		}
		if !strings.Contains(msg, "workspace_path and viewport") || !strings.Contains(msg, "running and paused") ||
			!strings.Contains(msg, "zero_rate overlaps playState counts") || !strings.Contains(msg, "dispatched=true but state is unchanged") ||
			!strings.Contains(msg, "layout.animations.svg_transform_overlaps") ||
			!strings.Contains(msg, "layout.svg_parse hints") || !strings.Contains(msg, "layout.svg_groups.boxes") ||
			!strings.Contains(msg, "layout.images.broken, pending and limited") ||
			textOnly && strings.Contains(msg, "optional screenshot") {
			t.Fatalf("inconsistent shared browser checks with textOnly=%t", textOnly)
		}
	}
}

func TestSupervisorSingleFileDeliveryGuidanceRequiresWorkspaceChange(t *testing.T) {
	for _, writable := range []bool{false, true} {
		request := llm.ChatRequest{Tools: []llm.ToolSpec{{Name: "browser_navigate"}}}
		if writable {
			request.Tools = append(request.Tools, llm.ToolSpec{Name: "workspace_change"})
		}
		msg := supervisorToolExposureRequest(request, supervisorToolExposureContext{agentBrowserDelivery: true}, 0).Messages[0]
		for _, phrase := range []string{
			"directly on the final path", "Avoid fragment files and assembly scripts", `expected_sha256="missing"`,
			"For a new file, prefer one complete write", "valid document skeleton", "unique anchors",
			"existing file, combine related changes in one action=propose_patch", "ordered replacements",
			"short, unique old_text", "new_text", "expected_occurrences only for intentional repeats",
			"Never overwrite it with a temporary placeholder", "replace only for a complete rewrite",
			"expected_sha256 to the current whole-file content_sha256 from workspace_read", "read just the needed lines",
			"next workspace_change on the same workspace and path", "reuse proposed_sha256 without rereading only if",
			`latest result for that file is a create or replace with status="applied", file_written=true and replayed=false`,
			"Never use a pending proposal, replay, page hash or result digest", "or derive workspace_apply arguments",
			"After a conflict use workspace_read to refresh the current text and hash before retrying",
			"pending approvals", "return continue", "Once verified, deliver the result",
		} {
			if strings.Contains(msg.Content, phrase) != writable {
				t.Fatalf("guidance %q with workspace_change=%t: %s", phrase, writable, msg.Content)
			}
		}
		if strings.Contains(msg.Content, "After a write or conflict") {
			t.Fatal("a confirmed write still forces a redundant reread")
		}
	}
}

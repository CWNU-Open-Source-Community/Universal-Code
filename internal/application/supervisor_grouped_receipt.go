package application

import (
	"encoding/json"
	"strings"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

const groupedReceiptHint = "Rows inherit run_id, turn and attempt_id from the preceding row if omitted. Each row's result_sha256 is its original_result.expected_sha256.\n"

// Keep one complete JSON line per selected receipt. Only identical adjacent
// identities and the duplicate result digest are factored out, after fitting.
// In particular, don't abbreviate a history_read source ID or an edit digest.
func groupedBoundaryView(plan supervisorBoundaryReceipt, entries []map[string]any) string {
	if len(entries) < 2 || len(entries) != len(plan.Calls) || len(plan.SummaryLines) != 0 {
		return ""
	}
	var view strings.Builder
	view.WriteString(supervisorBoundaryReceiptPrefix)
	view.WriteString(groupedReceiptHint)
	for i, entry := range entries {
		call := &plan.Calls[i]
		ref, ok := entry["original_result"].(domain.HistoryReadRequest)
		if !ok || ref.Part != "result" || ref.ExpectedSHA256 == "" || entry["result_sha256"] != ref.ExpectedSHA256 ||
			entry["run_id"] != call.RunID || entry["turn"] != call.Turn || entry["attempt_id"] != call.AttemptID || entry["call_id"] != call.CallID {
			return ""
		}
		item := cloneBoundaryReceiptEntry(entry)
		delete(item, "result_sha256")
		if i > 0 {
			view.WriteByte('\n')
			prev := &plan.Calls[i-1]
			if prev.RunID == call.RunID && prev.Turn == call.Turn && prev.AttemptID == call.AttemptID {
				delete(item, "run_id")
				delete(item, "turn")
				delete(item, "attempt_id")
			}
		}
		line, err := json.Marshal(item)
		if err != nil {
			return ""
		}
		view.Write(line)
	}
	view.WriteString(supervisorBoundaryReceiptSuffix(len(entries), plan.Returned))
	return view.String()
}

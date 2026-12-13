package application

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
)

func TestRunTestsModelProjectionKeepsVerificationReceipt(t *testing.T) {
	adapter := json.RawMessage(`{"kind":"host_unsandboxed","backend":"local","network_policy":"host"}`)
	proof := json.RawMessage(`{"exit_code":0,"tree_reaped":true,"adapter":` + string(adapter) + `}`)
	body, err := json.Marshal(map[string]any{
		"version": runner.CommandRuntimeResultVersion, "action": "run", "adapter": adapter,
		"verification_receipt": proof,
		"jobs": []map[string]any{
			{"id": "same", "adapter": adapter, "stdout_sha256": "test-output"},
			{"id": "different", "adapter": json.RawMessage(`{"backend":"other"}`)},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	source, err := marshalSupervisorToolResultEnvelope(supervisorToolResultEnvelope{
		Version: supervisorToolResultVersion, Tool: "run_tests", Status: "completed", Stdout: string(body),
		Metadata: map[string]string{"backend": "local", "isolation_grade": "different", "job_1_artifact_stdout_id": "full-output"},
	})
	if err != nil {
		t.Fatal(err)
	}
	wire, err := supervisorToolContextResult(domain.SupervisorToolCall{
		ToolName: "run_tests", Status: domain.SupervisorToolCompleted, ResultJSON: string(source),
	})
	var result supervisorToolResultEnvelope
	if err != nil || json.Unmarshal([]byte(wire), &result) != nil {
		t.Fatalf("test projection: %v", err)
	}
	var projected struct {
		Receipt json.RawMessage              `json:"verification_receipt"`
		Adapter json.RawMessage              `json:"adapter"`
		Jobs    []map[string]json.RawMessage `json:"jobs"`
	}
	if json.Unmarshal([]byte(result.Stdout), &projected) != nil || len(projected.Jobs) != 2 ||
		!bytes.Equal(projected.Receipt, proof) || projected.Adapter != nil || projected.Jobs[0]["adapter"] != nil ||
		projected.Jobs[0]["stdout_sha256"] == nil || projected.Jobs[1]["adapter"] == nil {
		t.Fatal("test projection must keep the exact verification receipt and distinct job details")
	}
	if _, present := result.Metadata["backend"]; present || result.Metadata["isolation_grade"] != "different" ||
		result.Metadata["job_1_artifact_stdout_id"] != "full-output" {
		t.Fatal("test projection dropped unique metadata or kept a duplicate backend")
	}
}

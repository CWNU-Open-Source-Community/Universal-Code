package application

import (
	"bytes"
	"encoding/json"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/runner"
)

// The verification receipt stays intact. Remove only exact copies of its
// adapter and model-facing metadata already present in the native test result.
func supervisorRunTestsContextResult(call domain.SupervisorToolCall) (string, error) {
	var envelope supervisorToolResultEnvelope
	if call.Status != domain.SupervisorToolCompleted || json.Unmarshal([]byte(call.ResultJSON), &envelope) != nil ||
		envelope.Version != supervisorToolResultVersion || envelope.Tool != call.ToolName || envelope.Truncated {
		return call.ResultJSON, nil
	}
	var body map[string]json.RawMessage
	if json.Unmarshal([]byte(envelope.Stdout), &body) != nil || string(body["version"]) != `"`+runner.CommandRuntimeResultVersion+`"` {
		return call.ResultJSON, nil
	}
	var proof, adapter map[string]json.RawMessage
	if json.Unmarshal(body["verification_receipt"], &proof) != nil || json.Unmarshal(body["adapter"], &adapter) != nil ||
		len(adapter) == 0 || !bytes.Equal(proof["adapter"], body["adapter"]) {
		return call.ResultJSON, nil
	}
	var jobs []map[string]json.RawMessage
	if json.Unmarshal(body["jobs"], &jobs) != nil {
		return call.ResultJSON, nil
	}
	for _, job := range jobs {
		if bytes.Equal(job["adapter"], proof["adapter"]) {
			delete(job, "adapter")
		}
	}
	jobsJSON, err := json.Marshal(jobs)
	if err != nil {
		return "", err
	}
	body["jobs"] = jobsJSON
	delete(body, "adapter")
	for key, field := range map[string]string{
		"adapter_kind": "kind", "backend": "backend", "backend_identity": "backend_identity",
		"backend_generation": "generation", "isolation_grade": "isolation_grade",
		"network": "network_policy", "credentials": "credential_policy",
	} {
		removeRepeatedTestField(envelope.Metadata, key, adapter[field])
	}
	removeRepeatedTestField(envelope.Metadata, "action", body["action"])
	bodyJSON, err := json.Marshal(body)
	if err != nil {
		return "", err
	}
	envelope.Stdout = string(bodyJSON)
	raw, err := marshalSupervisorToolResultEnvelope(envelope)
	return string(raw), err
}

func removeRepeatedTestField(metadata map[string]string, key string, encoded json.RawMessage) {
	var value string
	if json.Unmarshal(encoded, &value) == nil && metadata[key] == value {
		delete(metadata, key)
	}
}

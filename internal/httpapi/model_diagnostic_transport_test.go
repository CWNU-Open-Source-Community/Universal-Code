package httpapi

import (
	"bytes"
	"encoding/json"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/modelregistry"
)

func TestModelProbeHTTPStatusProjection(t *testing.T) {
	d := providerDiagnosticView(modelregistry.DiagnosticResult{UpstreamHTTPStatus: 500, SuggestedTransport: llm.HarnessTransportOpenAIResponses})
	if d.UpstreamHTTPStatus != 500 || d.SuggestedTransport != "openai_responses" {
		t.Fatal("diagnostic lost protocol evidence")
	}
	q := modelHarnessQualificationView(modelregistry.HarnessQualificationResult{UpstreamHTTPStatus: 503})
	if q.UpstreamHTTPStatus != 503 {
		t.Fatal("lost qualification status")
	}
	for _, view := range []any{providerDiagnosticView(modelregistry.DiagnosticResult{}), modelHarnessQualificationView(modelregistry.HarnessQualificationResult{})} {
		encoded, err := json.Marshal(view)
		if err != nil || bytes.Contains(encoded, []byte("upstream_http_status")) || bytes.Contains(encoded, []byte("suggested_transport")) {
			t.Fatal("empty probe added evidence")
		}
	}
}

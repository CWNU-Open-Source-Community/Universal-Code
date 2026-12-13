package githubreview

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestExecuteWriteUsesExactPreviewAndRecoversReplyWithoutDuplicate(t *testing.T) {
	const (
		baseSHA  = "1111111111111111111111111111111111111111"
		headSHA  = "2222222222222222222222222222222222222222"
		mergeSHA = "3333333333333333333333333333333333333333"
	)
	now := time.Date(2026, 8, 21, 6, 0, 0, 0, time.UTC)
	var mutations atomic.Int32
	var mu sync.Mutex
	storedBody := ""
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/repos/acme/widget/pulls/7":
			writeFixtureJSON(t, writer, writePullFixture(now, baseSHA, headSHA))
		case "/repos/acme/widget/compare/" + baseSHA + "..." + headSHA:
			writeFixtureJSON(t, writer, map[string]any{"merge_base_commit": map[string]any{"sha": mergeSHA}})
		case "/graphql":
			var payload struct {
				Query     string         `json:"query"`
				Variables map[string]any `json:"variables"`
			}
			if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
				t.Fatal(err)
			}
			if strings.Contains(payload.Query, "query($id") {
				mu.Lock()
				body := storedBody
				mu.Unlock()
				comments := []map[string]any{}
				if body != "" {
					comments = append(comments, map[string]any{"id": "reply_node", "body": body,
						"url": "https://github.com/acme/widget/pull/7#discussion_r99"})
				}
				writeFixtureJSON(t, writer, map[string]any{"data": map[string]any{"node": map[string]any{
					"id": "thread_node", "isResolved": false,
					"comments": map[string]any{"nodes": comments}}}})
				return
			}
			if strings.Contains(payload.Query, "addPullRequestReviewThreadReply") {
				mutations.Add(1)
				mu.Lock()
				storedBody, _ = payload.Variables["body"].(string)
				mu.Unlock()
				writeFixtureJSON(t, writer, map[string]any{"data": map[string]any{
					"addPullRequestReviewThreadReply": map[string]any{"comment": map[string]any{
						"id": "reply_node", "databaseId": 99,
						"url": "https://github.com/acme/widget/pull/7#discussion_r99"}}}})
				return
			}
			http.Error(writer, "unexpected GraphQL", http.StatusBadRequest)
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	client, ref := newPATTestClient(t, server)
	client.network.WriteEnabled = true
	client.now = func() time.Time { return now }
	repo, _ := ParseRepository("acme/widget")
	identity := PullRequestIdentity{Repository: repo, Number: 7, NodeID: "PR_node_7",
		State: "open", Fork: true, BaseRef: "main", BaseSHA: baseSHA,
		HeadRef: "feature", HeadSHA: headSHA, MergeBaseSHA: mergeSHA, UpdatedAt: now}
	spec := WriteSpec{ProtocolVersion: WriteProtocolVersion, Operation: WriteReply,
		Identity: identity, Credential: ref, CapabilityGeneration: strings.Repeat("a", 64),
		TargetID: "thread_node", Body: "Fixed in the latest commit.", Reviewers: []string{},
		LocalChangeSummary: "one bounded hunk", ValidationSummary: "go test ./internal/githubreview passed"}
	preview, err := NewWritePreview(spec, now)
	if err != nil {
		t.Fatal(err)
	}
	first, err := client.ExecuteWrite(context.Background(), spec, preview)
	if err != nil || first.Status != ReceiptSucceeded || first.Recovered ||
		mutations.Load() != 1 || first.ResultID != "reply_node" {
		t.Fatalf("first GitHub write failed: %v %#v mutations=%d", err, first, mutations.Load())
	}
	second, err := client.ExecuteWrite(context.Background(), spec, preview)
	if err != nil || second.Status != ReceiptRecovered || !second.Recovered || mutations.Load() != 1 {
		t.Fatalf("GitHub write was duplicated instead of recovered: %v %#v mutations=%d",
			err, second, mutations.Load())
	}
	mu.Lock()
	body := storedBody
	mu.Unlock()
	if preview.IdempotencyMarker != "universal-code-"+strings.TrimPrefix(preview.ID, "ghw-") ||
		body != spec.Body+"\n\n<!-- universal-code-github-review:"+preview.IdempotencyMarker+" -->" {
		t.Fatalf("outbound body has invalid idempotency evidence: %q", body)
	}
}

func TestLegacyWritePreviewIsObservationOnly(t *testing.T) {
	// Freeze the pre-rename v1 markers and approval digests independently of NewWritePreview.
	for _, tc := range []struct {
		operation                  WriteOperation
		marker, approval, resultID string
	}{
		{WriteReply, "prayu-74addc1e818eba7d0a84eb4639095c6a",
			"b54d46bd5e4bf05a3e249f9ad039c50c853331007332768f80b60264727e9ed8", "existing_reply"},
		{WriteSubmitReview, "prayu-4f181d7a09f60b323d62c919c0bb5c92",
			"1f0fb8883ec4db72bd3eb346c602aabd0778a4374a2e0cd3196187fe2fdc2f2a", "existing_review"},
	} {
		t.Run(string(tc.operation), func(t *testing.T) {
			client, spec, current, counts := reviewWriteDispatchFixture(t, tc.operation, "success")
			legacy := current
			legacy.IdempotencyMarker, legacy.ApprovalFingerprint = tc.marker, tc.approval
			if _, err := ReviewWriteOperation(spec, legacy); err == nil {
				t.Fatal("legacy preview became a dispatchable operation")
			}
			if _, err := client.ExecuteWrite(t.Context(), spec, legacy); err == nil || counts.requests.Load() != 0 {
				t.Fatalf("legacy preview reached execution: %v requests=%d", err, counts.requests.Load())
			}
			for name, change := range map[string]func(*WritePreview){
				"marker":     func(p *WritePreview) { p.IdempotencyMarker += "0" },
				"approval":   func(p *WritePreview) { p.ApprovalFingerprint = current.ApprovalFingerprint },
				"credential": func(p *WritePreview) { p.Credential.Kind = AuthOAuthUser },
				"identity":   func(p *WritePreview) { p.Identity.HeadRef = "changed" },
				"body":       func(p *WritePreview) { p.BodySHA256 = strings.Repeat("d", 64) },
				"summary":    func(p *WritePreview) { p.ValidationSummary = "changed" },
			} {
				bad := legacy
				change(&bad)
				if _, err := client.RecoverWrite(t.Context(), spec, bad); err == nil || counts.requests.Load() != 0 {
					t.Fatalf("changed %s reached recovery: %v requests=%d", name, err, counts.requests.Load())
				}
			}
			wrong := spec.Body + "\n\n<!-- universal-code-github-review:" + current.IdempotencyMarker + " -->"
			counts.existingBody.Store(&wrong)
			missing, err := client.RecoverWrite(t.Context(), spec, legacy)
			if err == nil || missing.ErrorCode != string(FailureInterrupted) || counts.mutations.Load() != 0 {
				t.Fatalf("legacy recovery without an exact marker: %v %#v", err, missing)
			}
			body := spec.Body + "\n\n<!-- prayu-github-review:" + tc.marker + " -->"
			counts.existingBody.Store(&body)
			recovered, err := client.RecoverWrite(t.Context(), spec, legacy)
			if err != nil || !recovered.Recovered || recovered.Status != ReceiptRecovered ||
				recovered.IdempotencyMarker != tc.marker || recovered.ResultID != tc.resultID || counts.mutations.Load() != 0 {
				t.Fatalf("legacy recovery: %v %#v mutations=%d", err, recovered, counts.mutations.Load())
			}
			repeated, err := client.ExecuteWrite(t.Context(), spec, current)
			if err != nil || !repeated.Recovered || repeated.IdempotencyMarker != tc.marker ||
				repeated.ResultID != tc.resultID || counts.mutations.Load() != 0 {
				t.Fatalf("fresh preview repeated a legacy write: %v %#v mutations=%d", err, repeated, counts.mutations.Load())
			}
		})
	}
}

func TestExecuteWriteRejectsRemoteHeadDriftBeforeMutation(t *testing.T) {
	base := strings.Repeat("1", 40)
	head := strings.Repeat("2", 40)
	driftedHead := strings.Repeat("4", 40)
	merge := strings.Repeat("3", 40)
	now := time.Date(2026, 8, 21, 7, 0, 0, 0, time.UTC)
	var mutations atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		writer.Header().Set("Content-Type", "application/json")
		switch request.URL.Path {
		case "/repos/acme/widget/pulls/7":
			writeFixtureJSON(t, writer, writePullFixture(now, base, driftedHead))
		case "/repos/acme/widget/compare/" + base + "..." + driftedHead:
			writeFixtureJSON(t, writer, map[string]any{"merge_base_commit": map[string]any{"sha": merge}})
		case "/graphql":
			mutations.Add(1)
			writeFixtureJSON(t, writer, map[string]any{"data": map[string]any{}})
		default:
			http.NotFound(writer, request)
		}
	}))
	defer server.Close()
	client, ref := newPATTestClient(t, server)
	client.network.WriteEnabled = true
	client.now = func() time.Time { return now }
	repo, _ := ParseRepository("acme/widget")
	identity := PullRequestIdentity{Repository: repo, Number: 7, NodeID: "PR_node_7",
		State: "open", Fork: true, BaseRef: "main", BaseSHA: base,
		HeadRef: "feature", HeadSHA: head, MergeBaseSHA: merge, UpdatedAt: now}
	spec := WriteSpec{ProtocolVersion: WriteProtocolVersion, Operation: WriteResolve,
		Identity: identity, Credential: ref, CapabilityGeneration: strings.Repeat("a", 64),
		TargetID: "thread_node", Reviewers: []string{}}
	preview, err := NewWritePreview(spec, now)
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.ExecuteWrite(context.Background(), spec, preview)
	var typed *Error
	if !errors.As(err, &typed) || typed.Code != FailureDrift || mutations.Load() != 0 {
		t.Fatalf("remote head drift did not fail before mutation: %v mutations=%d", err, mutations.Load())
	}
}

func TestWriteSpecRejectsSecretAndReservedMarker(t *testing.T) {
	repo, _ := ParseRepository("acme/widget")
	now := time.Now().UTC()
	identity := PullRequestIdentity{Repository: repo, Number: 1, NodeID: "PR_1",
		State: "open", BaseRef: "main", BaseSHA: strings.Repeat("1", 40),
		HeadRef: "head", HeadSHA: strings.Repeat("2", 40),
		MergeBaseSHA: strings.Repeat("3", 40), UpdatedAt: now}
	base := WriteSpec{ProtocolVersion: WriteProtocolVersion, Operation: WriteReply,
		Identity: identity, Credential: CredentialReference{Name: "github", Kind: AuthFineGrainedPAT},
		CapabilityGeneration: strings.Repeat("a", 64), TargetID: "thread", Reviewers: []string{}}
	for _, body := range []string{"github_pat_abcdefghijklmnopqrstuvwxyz0123456789",
		"<!-- universal-code-github-review:forged -->", "<!-- prayu-github-review:forged -->"} {
		spec := base
		spec.Body = body
		if _, err := NewWritePreview(spec, now); err == nil {
			t.Fatalf("unsafe GitHub write body was accepted: %q", body)
		}
	}
}

func writePullFixture(now time.Time, base, head string) map[string]any {
	return map[string]any{"number": 7, "node_id": "PR_node_7", "state": "open",
		"title": "title", "body": "body", "draft": false, "merged": false,
		"updated_at": now, "user": map[string]any{"login": "octocat"},
		"base": map[string]any{"ref": "main", "sha": base,
			"repo": map[string]any{"node_id": "R_node", "full_name": "acme/widget", "private": false}},
		"head": map[string]any{"ref": "feature", "sha": head,
			"repo": map[string]any{"full_name": "fork/widget"}}}
}

func TestStoredReviewQuotingRetiredMarkerIsObservationOnly(t *testing.T) {
	client, spec, preview, counts := reviewWriteDispatchFixture(t, WriteReply, "success")
	// This review was accepted between the rename and reserving both prefixes.
	spec.Body = "Discussion: <!-- prayu-github-review:example -->"
	preview.BodySummary = spec.Body
	preview.ID = "ghw-225cdb56d8cf552c846367637ec78247"
	preview.IdempotencyMarker = "universal-code-225cdb56d8cf552c846367637ec78247"
	preview.ApprovalFingerprint = "8c8b966c26f45a89c13377352e76f9c82e0172e612e0bca138183cf27702aae0"
	preview.BodySHA256 = "1cc6e2f38cc5fd0821abb2309aea3b85db52f1949654fea24b10fac9cac6ada1"
	if _, err := NewWritePreview(spec, preview.CreatedAt); err == nil {
		t.Fatal("admitted a new review quoting a reserved marker")
	}
	if _, err := client.ExecuteWrite(t.Context(), spec, preview); err == nil || counts.requests.Load() != 0 {
		t.Fatalf("historical text reached dispatch: %v", err)
	}
	body := spec.Body + "\n\n" + markerFor(preview)
	counts.existingBody.Store(&body)
	r, err := client.RecoverWrite(t.Context(), spec, preview)
	if err != nil || !r.Recovered || r.IdempotencyMarker != preview.IdempotencyMarker || counts.mutations.Load() != 0 {
		t.Fatalf("historical review not observed: %v %#v", err, r)
	}
	spec.Body += " changed"
	if _, err := client.RecoverWrite(t.Context(), spec, preview); err == nil {
		t.Fatal("accepted changed review text")
	}
}

package webevidence

import (
	"fmt"
	"strings"
	"testing"
)

func TestSearchPublicationDate(t *testing.T) {
	for raw, want := range map[string]string{
		"2024-02-29":                    "2024-02-29",
		"2024-03-01T00:05:00+08:00":     "2024-03-01T00:05:00+08:00",
		"2024-12-31T21:30:00.123+00:00": "2024-12-31T21:30:00.123Z",
		"":                              "", "2025-02-29": "", "2026-03-30T19:35:00": "",
		"2026-03-30T19:35:00+24:00": "", "2026-03-30T19:35:00+02:60": "",
		"yesterday": "", "2020-05-01\nadditional text": "",
	} {
		if got := searchPublicationDate(raw); got != want {
			t.Errorf("%q became %q, want %q", raw, got, want)
		}
	}
}

func TestNativeSearchCoverageRetainsOrderAndLaterSites(t *testing.T) {
	// Subdomains of the same publisher may fill a whole result page.
	var sources []string
	for i := 1; i <= 10; i++ {
		sources = append(sources, fmt.Sprintf(`{"url":"https://edition%d.example.co.uk/story","title":"edition %d"}`, i, i))
	}
	sources = append(sources, `{"url":"http://unsafe.example/"}`,
		`{"url":"https://research.example.edu/original","published_at":"2023-11-18"}`,
		`{"url":"https://www.example.org/archive","published_date":"2023-11-17"}`,
		`{"url":"https://research.example.edu/original","title":"record"}`)
	body := []byte(`{"status":"completed","output":[{"type":"web_search_call","status":"completed","action":{"type":"search","sources":[` +
		strings.Join(sources, ",") + `]}}]}`)
	for _, limit := range []int{1, 3, 6, MaxSources} {
		got, observed, err := parseResponsesSearchResults(body, limit, true)
		if err != nil || !observed || len(got) != limit {
			t.Fatalf("limit=%d sources=%v err=%v", limit, got, err)
		}
		for i, item := range got {
			if item.Rank != i+1 || (i < (limit+1)/2 && item.Title != fmt.Sprintf("edition %d", i+1)) {
				t.Errorf("top results or ranks changed at limit %d: %#v", limit, got)
			}
		}
		if limit >= 3 {
			i := max((limit+1)/2, limit-2)
			if got[i].URL != "https://research.example.edu/original" || got[i].Title != "record" || got[i].PublishedAt != "2023-11-18" {
				t.Errorf("missing original record at limit %d: %#v", limit, got)
			}
		}
		if limit >= 6 && got[limit-1].PublishedAt != "2023-11-17" {
			t.Errorf("missing archive at limit %d", limit)
		}
	}
}

func TestNativeSearchCoverageDoesNotDropSameSiteOrInventRows(t *testing.T) {
	rows := []ProviderResult{
		{URL: "https://docs.example.com/v1", Rank: 1},
		{URL: "https://news.example.com/v2", Rank: 2},
		{URL: "https://docs.example.com/v3", Rank: 3},
		{URL: "https://docs.example.com/v4", Rank: 4},
	}
	for _, limit := range []int{1, 2, 3, 4, 10} {
		got := selectNativeSources(rows, limit)
		if len(got) != min(limit, len(rows)) {
			t.Fatalf("limit=%d got=%v", limit, got)
		}
		for i, r := range got {
			if r != rows[i] {
				t.Fatalf("limit=%d rank=%d source changed: %+v", limit, i, r)
			}
		}
	}
}

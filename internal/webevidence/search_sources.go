package webevidence

import (
	"net/url"
	"strings"
	"time"

	"golang.org/x/net/publicsuffix"
)

// Keep the precision supplied by the provider. A date has no time zone.
// Relative ages and timestamps without a zone cannot be replayed reliably.
func searchPublicationDate(raw string) string {
	value := strings.TrimSpace(raw)
	if len(value) == len(time.DateOnly) {
		if day, err := time.Parse(time.DateOnly, value); err == nil && day.Year() > 0 {
			return value
		}
		return ""
	}
	if len(value) < len("2006-01-02T15:04:05Z") || len(value) > len(time.RFC3339Nano) {
		return ""
	}
	// time.Parse also accepts +24:00 and silently carries minute 60.
	if !strings.HasSuffix(value, "Z") {
		zone := value[len(value)-6:]
		if zone[1:3] > "23" || zone[4:] > "59" {
			return ""
		}
	}
	instant, err := time.Parse(time.RFC3339Nano, value)
	if err != nil || instant.Year() < 1 {
		return ""
	}
	return instant.Format(time.RFC3339Nano)
}

// SearchSite groups public search results for coverage only. Never use it
// to decide whether a source is trustworthy or within a network allowlist.
func SearchSite(canonical string) string {
	u, err := url.Parse(canonical)
	if err != nil {
		return ""
	}
	host := u.Hostname()
	if site, err := publicsuffix.EffectiveTLDPlusOne(host); err == nil {
		return site
	}
	return host
}

// Preserve the top half and use the remaining slots to broaden coverage if
// one site crowds out other results. Emit the selected sources in provider
// order. This operates solely on the candidates from this hosted call.
func selectNativeSources(candidates []ProviderResult, limit int) []ProviderResult {
	if len(candidates) <= limit {
		return candidates
	}
	keep := make([]bool, len(candidates))
	seen := make(map[string]bool, limit)
	count := 0
	for i, candidate := range candidates {
		site := SearchSite(candidate.URL)
		if i < (limit+1)/2 || !seen[site] {
			keep[i], seen[site] = true, true
			count++
			if count == limit {
				break
			}
		}
	}
	out := make([]ProviderResult, 0, limit)
	for i, candidate := range candidates {
		if !keep[i] {
			if count == limit {
				continue
			}
			count++
		}
		candidate.Rank = len(out) + 1
		out = append(out, candidate)
		if len(out) == limit {
			break
		}
	}
	return out
}

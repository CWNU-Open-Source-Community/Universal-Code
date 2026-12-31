package modelregistry

import (
	"context"
	"fmt"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/llm"
)

// snapshotCatalogFixture builds genuine disabled-provider metadata, without
// credentials, network access, or model calls. For the registered negative
// control only, a single provider's name selects the local mock router.
func snapshotCatalogFixture(providerCount, modelCount int, registered bool) *Registry {
	r := &Registry{
		router:                llm.NewDefaultRouter(),
		available:             map[string]struct{}{"mock": {}},
		qualificationStatuses: map[string]persistedQualificationStatus{},
	}
	for i := 0; i < providerCount; i++ {
		models := make([]string, modelCount)
		for j := range models {
			models[j] = fmt.Sprintf("example-model-%03d", j)
		}
		name := fmt.Sprintf("metadata-fixture-%02d", i)
		definition := ProviderDefinition{
			ID: name, Version: ProviderDefinitionVersion, Models: models,
			DefaultModel: models[0], DisplayName: name,
			EndpointURL:               "https://example.invalid/v1",
			Transport:                 ProviderTransportOpenAIChatCompletions,
			SearchMode:                ProviderSearchModeDisabled,
			NativeWebSearchCapability: NativeWebSearchUnsupported,
			Enabled:                   false, Revision: 1,
		}
		if err := definition.Validate(); err != nil {
			panic(err)
		}
		if err := r.registerCustomProvider(context.Background(), definition); err != nil {
			panic(err)
		}
		if registered {
			r.providers[i].Name = "mock"
			r.providers[i].Status = ProviderAvailable
			r.providers[i].Enabled = true
		}
	}
	return r
}

var benchmarkCatalogSnapshotResult Snapshot

func BenchmarkCatalogSnapshotFallback(b *testing.B) {
	for _, fixture := range []struct {
		name              string
		providers, models int
		registered        bool
	}{
		{"smallDisabled", 1, 1, false},
		{"eightDisabled", 1, 8, false},
		{"oneDisabled128", 1, 128, false},
		{"eightDisabled128", 8, 128, false},
		{"sixtyFourDisabled128", 64, 128, false},
		{"oneRegistered128", 1, 128, true},
		{"oneRegistered", 1, 1, true},
	} {
		b.Run(fixture.name, func(b *testing.B) {
			r := snapshotCatalogFixture(fixture.providers, fixture.models, fixture.registered)
			b.ReportAllocs()
			for b.Loop() {
				benchmarkCatalogSnapshotResult = r.Snapshot()
			}
		})
	}
}

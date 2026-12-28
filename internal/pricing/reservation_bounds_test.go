package pricing

import (
	"math"
	"testing"
)

func TestReservationCoversRoundedCachePartitions(t *testing.T) {
	for _, e := range []Entry{
		{InputPerMillionMicros: 140_000, CacheReadPerMillionMicros: testPrice(14_000)},
		{InputPerMillionMicros: 1_500_000, CacheReadPerMillionMicros: testPrice(1_499_999), CacheCreationPerMillionMicros: testPrice(2), CacheCreation5mPerMillionMicros: testPrice(1_400_000), CacheCreation1hPerMillionMicros: testPrice(1_300_000)},
		{InputPerMillionMicros: 1, CacheReadPerMillionMicros: testPrice(0), CacheCreationPerMillionMicros: testPrice(1), CacheCreation5mPerMillionMicros: testPrice(0), CacheCreation1hPerMillionMicros: testPrice(1)},
	} {
		for n := int64(0); n <= 12; n++ {
			reserve := e.ReserveCost(n, 0, 0)
			for read := int64(0); read <= n; read++ {
				for creation := int64(0); creation <= n-read; creation++ {
					base := TokenUsage{InputTokens: n, CacheReadTokens: read, CacheCreationTokens: creation}
					check := func(u TokenUsage) {
						t.Helper()
						cost, err := e.UsageCost(u, 0)
						if err == nil && cost > reserve {
							t.Fatalf("reserve %d below settlement %d for usage %+v", reserve, cost, u)
						}
					}
					check(base)
					base.CacheCreationBreakdownKnown = true
					for short := int64(0); short <= creation; short++ {
						base.CacheCreation5mTokens, base.CacheCreation1hTokens = short, creation-short
						check(base)
					}
				}
			}
		}
	}
}

func TestReservationAvoidsUnusedRoundingHeadroom(t *testing.T) {
	for _, tc := range []struct {
		e       Entry
		n, want int64
	}{
		{Entry{InputPerMillionMicros: 250_000}, 12, 3},
		{Entry{InputPerMillionMicros: 1_000_000, CacheReadPerMillionMicros: testPrice(250_000)}, 12, 12},
		{Entry{InputPerMillionMicros: 200_000, CacheReadPerMillionMicros: testPrice(0)}, 12, 3},
		{Entry{InputPerMillionMicros: 1, CacheReadPerMillionMicros: testPrice(1), CacheCreationPerMillionMicros: testPrice(1), CacheCreation5mPerMillionMicros: testPrice(1), CacheCreation1hPerMillionMicros: testPrice(1)}, 1, 1},
	} {
		if got := tc.e.ReserveCost(tc.n, 0, 0); got != tc.want {
			t.Fatalf("reserve %d for %d tokens; want %d", got, tc.n, tc.want)
		}
	}
}

func TestTokenPriceSaturatesOnlyWhenFinalAmountOverflows(t *testing.T) {
	// A valid large imported price and a request that still costs less than
	// MaxMicros. Only the intermediate product exceeds int64.
	const rate int64 = 10_000_000_000_001
	e := Entry{InputPerMillionMicros: rate}
	const tokens int64 = 2_000_005
	const want int64 = 20_000_050_000_003
	if got := e.ReserveCost(tokens, 0, 0); got != want {
		t.Fatalf("reservation = %d, want %d", got, want)
	}
	if got, err := e.UsageCost(TokenUsage{InputTokens: tokens}, 0); err != nil || got != want {
		t.Fatalf("settlement = %d, %v; want %d", got, err, want)
	}
	if got := e.ReserveCost(math.MaxInt64, 0, 0); got != math.MaxInt64 {
		t.Fatalf("unrepresentable cost = %d", got)
	}
}

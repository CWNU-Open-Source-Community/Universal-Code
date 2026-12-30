package webevidence

import (
	"crypto/sha256"
	"slices"
)

// Both native adapters use small, process-local caches indexed by private
// digests. Keep the map and its write-order queue in step under the caller's
// mutex. Reads do not promote or evict unexpired observations.
type nativeSearchObservationKey = [sha256.Size]byte

func forgetNativeObservation[V any](entries map[nativeSearchObservationKey]V, order *[]nativeSearchObservationKey, key nativeSearchObservationKey) {
	if _, ok := entries[key]; !ok {
		return
	}
	delete(entries, key)
	if i := slices.Index(*order, key); i >= 0 {
		*order = slices.Delete(*order, i, i+1)
	}
}

func rememberNativeObservation[V any](entries map[nativeSearchObservationKey]V, order *[]nativeSearchObservationKey, key nativeSearchObservationKey, value V, limit int) {
	forgetNativeObservation(entries, order, key)
	if len(*order) == limit {
		forgetNativeObservation(entries, order, (*order)[0])
	}
	entries[key] = value
	*order = append(*order, key)
}

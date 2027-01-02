package store

import (
	"reflect"
	"testing"
)

func TestMigrationPlanSnapshotsAreIndependent(t *testing.T) {
	first, second := migrationPlan(), migrationPlan()
	if len(first) == 0 || !reflect.DeepEqual(first, second) {
		t.Fatal("inconsistent migration plans")
	}
	if &first[0] == &second[0] {
		t.Fatal("migration lists share storage")
	}
	for i, item := range first {
		if len(item.Statements) > 0 && &item.Statements[0] == &second[i].Statements[0] {
			t.Fatalf("migration %d shares its statement list", item.Version)
		}
	}
}

func BenchmarkMigrationPlanSnapshot(b *testing.B) {
	want := len(migrationPlan())
	b.ReportAllocs()
	for b.Loop() {
		if len(migrationPlan()) != want {
			b.Fatal("inconsistent migration plan length")
		}
	}
}

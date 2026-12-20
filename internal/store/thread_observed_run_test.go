package store

import (
	"errors"
	"testing"

	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/application"
	"github.com/CWNU-Open-Source-Community/Universal-Code/internal/domain"
)

func TestCompletedObservedRunChecksSharedLedgersBeforeSuccessor(t *testing.T) {
	for _, ledger := range []string{"unused", "tools", "money"} {
		t.Run(ledger, func(t *testing.T) {
			st, run := newMonetaryTestStore(t)
			c := t.Context()
			runs := application.NewRunService(st)
			if _, err := runs.Start(c, run.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := runs.Complete(c, run.ID); err != nil {
				t.Fatal(err)
			}
			thread, err := st.GetThreadByRun(c, run.ID)
			if err != nil {
				t.Fatal(err)
			}
			switch ledger {
			case "tools":
				_, err = st.db.ExecContext(c, "INSERT INTO run_tool_usage(run_id,consumed,updated_at) VALUES(?,?,?)", run.ID, run.Budget.MaxToolCalls, ts(run.CreatedAt))
			case "money":
				_, err = st.db.ExecContext(c, "INSERT INTO run_monetary_usage(run_id,reserved_micros,settled_micros,updated_at) VALUES(?,2000000,2000000,?)", run.ID, ts(run.CreatedAt))
			}
			if err != nil {
				t.Fatal(err)
			}
			tx, err := st.db.BeginTx(c, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = tx.Rollback() }()
			err = checkObservedThreadRunTx(c, tx, thread, run.ID)
			if ledger == "unused" && err != nil || ledger != "unused" && !errors.Is(err, domain.ErrObservedThreadRunStopped) {
				t.Fatalf("ledger=%s guard=%v", ledger, err)
			}
		})
	}
}

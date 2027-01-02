package signal_test

import (
	"testing"
	"time"

	"tgragnato.it/orbiter/internal/signal"
)

func TestEvaluationSnapshotDeduplicatesAndBoundsHistory(t *testing.T) {
	t.Parallel()

	dispatcher := signal.NewMemoryDispatcher()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	msg := signal.NewBuyMessage(now, "A", 0.5, 0.5, 100, "EUR")
	dispatcher.PublishEvaluation(now, []signal.Message{msg, msg})
	msg.CreatedAt = now.Add(time.Hour)
	dispatcher.PublishEvaluation(msg.CreatedAt, []signal.Message{msg})
	snapshot := dispatcher.Snapshot()
	assertRepeatedSnapshot(t, snapshot, msg.CreatedAt)

	dispatcher.PublishEvaluation(now.Add(2*time.Hour), nil)
	assertEmptySnapshot(t, dispatcher.Snapshot())
	dispatcher.PublishEvaluation(now.Add(3*time.Hour), []signal.Message{msg})
	assertReappearingHistory(t, dispatcher.Snapshot())

	for i := range 4097 {
		msg.Delta = float64(i)
		dispatcher.PublishEvaluation(now.Add(time.Duration(i+4)*time.Hour), []signal.Message{msg})
	}
	snapshot = dispatcher.Snapshot()
	assertBoundedHistory(t, snapshot)
	snapshot.Current[0].Instrument = "changed"
	snapshot.History[0].Instrument = "changed"
	assertSnapshotIsolation(t, dispatcher.Snapshot())
}

func assertRepeatedSnapshot(t *testing.T, snapshot signal.Snapshot, evaluatedAt time.Time) {
	t.Helper()
	if len(snapshot.Current) != 1 || len(snapshot.History) != 1 || !snapshot.EvaluatedAt.Equal(evaluatedAt) {
		t.Fatalf("repeated evaluation: %+v", snapshot)
	}
}

func assertEmptySnapshot(t *testing.T, snapshot signal.Snapshot) {
	t.Helper()
	if len(snapshot.Current) != 0 || len(snapshot.History) != 1 {
		t.Fatalf("empty evaluation did not invalidate current: %+v", snapshot)
	}
}

func assertReappearingHistory(t *testing.T, snapshot signal.Snapshot) {
	t.Helper()
	if len(snapshot.History) != 2 {
		t.Fatalf("reappearing signal history len = %d, want 2", len(snapshot.History))
	}
}

func assertBoundedHistory(t *testing.T, snapshot signal.Snapshot) {
	t.Helper()
	if len(snapshot.History) != 4096 {
		t.Fatalf("history len = %d, want 4096", len(snapshot.History))
	}
	if snapshot.History[0].Delta != 1 {
		t.Fatalf("oldest retained delta = %v, want 1", snapshot.History[0].Delta)
	}
}

func assertSnapshotIsolation(t *testing.T, snapshot signal.Snapshot) {
	t.Helper()
	if snapshot.Current[0].Instrument != "A" || snapshot.History[0].Instrument != "A" {
		t.Fatal("snapshot must not expose internal slices")
	}
}

func TestEvaluationPrefersCoreAlertForDuplicateSymbol(t *testing.T) {
	t.Parallel()

	dispatcher := signal.NewMemoryDispatcher()
	now := time.Now().UTC()
	buy := signal.NewBuyMessage(now, "A", 0.5, 0.5, 100, "EUR")
	alert := signal.NewCorePMCFloorAlert(now, "A", 50, 60)
	dispatcher.PublishEvaluation(now, []signal.Message{buy, alert, buy})
	snapshot := dispatcher.Snapshot()
	if len(snapshot.Current) != 1 ||
		snapshot.Current[0].Type != signal.TypeCorePMCFloorAlert ||
		len(snapshot.History) != 1 {
		t.Fatalf("expected one core alert: %+v", snapshot)
	}
}

func TestMemoryDispatcher(t *testing.T) {
	t.Parallel()

	dispatcher := signal.NewMemoryDispatcher()
	now := time.Now().UTC()
	msg1 := signal.NewBuyMessage(now, "A", 0.5, 0.5, 100, "EUR")
	msg2 := signal.NewSellMessage(now, "B", -0.5, 0.5, -100, "EUR")

	dispatchTestMessages(t, dispatcher, msg1, msg2)
	assertDrain(t, dispatcher)
}

func dispatchTestMessages(t *testing.T, dispatcher *signal.MemoryDispatcher, msg1, msg2 signal.Message) {
	t.Helper()

	if err := dispatcher.Dispatch(msg1); err != nil {
		t.Fatalf("Dispatch(msg1) error = %v", err)
	}
	if err := dispatcher.Dispatch(msg2); err != nil {
		t.Fatalf("Dispatch(msg2) error = %v", err)
	}

	msgs := dispatcher.Messages()
	if len(msgs) != 2 {
		t.Fatalf("Messages len = %d, want 2", len(msgs))
	}
	msgs[0].Instrument = "mutated"
	check := dispatcher.Messages()
	if check[0].Instrument != "A" {
		t.Fatalf("Messages should return copy, got %q", check[0].Instrument)
	}
}

func assertDrain(t *testing.T, dispatcher *signal.MemoryDispatcher) {
	t.Helper()

	drained := dispatcher.Drain()
	if len(drained) != 2 {
		t.Fatalf("Drain len = %d, want 2", len(drained))
	}
	if len(dispatcher.Messages()) != 0 {
		t.Fatalf("expected queue to be empty after Drain")
	}
}

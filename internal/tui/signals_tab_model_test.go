//nolint:testpackage // accesses unexported tui symbols (fakeSignalReadModel, SignalsTabModel fields)
package tui

import (
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"tgragnato.it/orbiter/internal/signal"
)

func TestSignalsShowAllPeriodsTogether(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	model := NewSignalsTabModelWithML(nil, nil)
	model.height = 50
	model.snapshot = signal.Snapshot{
		EvaluatedAt: now,
		Current:     []signal.Message{{Instrument: "CURRENT", CreatedAt: now}},
		History: []signal.Message{
			{Instrument: "OLD", CreatedAt: now.Add(-31 * 24 * time.Hour)},
			{Instrument: "MONTH", CreatedAt: now.Add(-20 * 24 * time.Hour)},
			{Instrument: "WEEK", CreatedAt: now.Add(-3 * 24 * time.Hour)},
			{Instrument: "DAY", CreatedAt: now.Add(-time.Hour)},
			{Instrument: "NEWEST", CreatedAt: now},
		},
	}
	model.rows = signalRows(model.snapshot, now)
	view := model.View()
	labels := []string{
		"Current", "History 24h", "History 7d", "History 30d",
		"CURRENT", "NEWEST", "WEEK", "MONTH",
	}
	for _, label := range labels {
		if !strings.Contains(view, label) {
			t.Fatalf("missing %q in combined view: %s", label, view)
		}
	}
	if strings.Contains(view, "OLD") || len(model.rows) != 10 {
		t.Fatalf("incorrect combined windows: %+v", model.rows)
	}
	if model.rows[1].period != "History 24h" || model.rows[1].message.Instrument != "NEWEST" {
		t.Fatalf("history not ordered newest first: %+v", model.rows)
	}
	model.height = 7
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyDown})
	model = updated.(SignalsTabModel)
	if model.offset != 1 {
		t.Fatalf("down offset = %d, want 1", model.offset)
	}
}

func TestSignalsDemoDisplaysAllPeriodsWithoutSwitching(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	messages := []signal.Message{
		{Instrument: "ALPHA", CreatedAt: now},
		{Instrument: "BETA", CreatedAt: now},
		{Instrument: "GAMMA", CreatedAt: now},
	}
	model := NewSignalsTabModelWithML(nil, nil)
	model.width = 150
	model.height = 22
	model.snapshot = signal.Snapshot{Current: messages, History: messages, EvaluatedAt: now}
	model.rows = signalRows(model.snapshot, now)
	view := model.View()
	for _, label := range []string{"Current", "History 24h", "History 7d", "History 30d"} {
		if !strings.Contains(view, label) {
			t.Fatalf("period %q not visible: %s", label, view)
		}
	}
	for _, symbol := range []string{"ALPHA", "BETA", "GAMMA"} {
		if count := strings.Count(view, symbol); count != 4 {
			t.Fatalf("%s appears %d times, want 4: %s", symbol, count, view)
		}
	}
	for _, removed := range []string{"Order:", "Last evaluation:", "cv [-1,+1]", "ML target:"} {
		if strings.Contains(view, removed) {
			t.Fatalf("unwanted text %q in table: %s", removed, view)
		}
	}
	if got, want := model.NavHint(), "12/12 signals · ↑/↓ scroll · g top · G bottom"; got != want {
		t.Fatalf("navigation = %q, want %q", got, want)
	}
}

func TestSignalsFitTerminalHeight(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	messages := []signal.Message{
		{Instrument: "ALPHA", CreatedAt: now},
		{Instrument: "BETA", CreatedAt: now},
		{Instrument: "GAMMA", CreatedAt: now},
	}
	model := NewSignalsTabModelWithML(nil, nil)
	model.width = 80
	model.height = 24
	model.snapshot = signal.Snapshot{Current: messages, History: messages, EvaluatedAt: now}
	model.rows = signalRows(model.snapshot, now)
	view := model.View()
	if lines := strings.Count(view, "\n") + 1; lines > model.height {
		t.Fatalf("view has %d lines, terminal content fits %d: %s", lines, model.height, view)
	}
}

func TestSignalsEmptyHorizonView(t *testing.T) {
	t.Parallel()

	model := NewSignalsTabModelWithML(nil, nil)
	model.height = 20
	view := model.View()
	if !strings.Contains(view, "No signals") || strings.Contains(view, "History") {
		t.Fatalf("unexpected empty horizon view: %s", view)
	}
}

func TestSignalsWindowBoundary(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	for period, duration := range []time.Duration{24 * time.Hour, 7 * 24 * time.Hour, 30 * 24 * time.Hour} {
		snapshot := signal.Snapshot{History: []signal.Message{
			{Instrument: "boundary", CreatedAt: now.Add(-duration)},
			{Instrument: "too old", CreatedAt: now.Add(-duration - time.Nanosecond)},
			{Instrument: "future", CreatedAt: now.Add(time.Nanosecond)},
		}}
		rows := signalRows(snapshot, now)
		label := []string{"History 24h", "History 7d", "History 30d"}[period]
		count := 0
		for _, row := range rows {
			if row.period == label && !row.empty {
				count++
				if row.message.Instrument != "boundary" {
					t.Fatalf("period %s included %q", label, row.message.Instrument)
				}
			}
		}
		if count != 1 {
			t.Fatalf("period %s boundary count = %d", label, count)
		}
	}
}

func TestSignalsCurrentStatus(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		snapshot signal.Snapshot
		want     string
	}{
		{signal.Snapshot{EvaluatedAt: now.Add(-signalStaleAfter)}, "Current"},
		{signal.Snapshot{EvaluatedAt: now.Add(-signalStaleAfter - time.Nanosecond)}, "Current (stale)"},
		{signal.Snapshot{EvaluatedAt: now, Error: "database unavailable"}, "Current (error)"},
		{signal.Snapshot{Error: "database unavailable"}, "Current (error)"},
	}
	for _, tt := range tests {
		if got := signalRows(tt.snapshot, now)[0].period; got != tt.want {
			t.Errorf("current period = %q, want %q", got, tt.want)
		}
	}
}

func TestSignalsIgnoreOutOfOrderSnapshots(t *testing.T) {
	t.Parallel()

	model := NewSignalsTabModelWithML(nil, nil)
	newer := signal.Snapshot{Revision: 2, EvaluatedAt: time.Now().UTC()}
	older := signal.Snapshot{
		Revision: 1,
		Current:  []signal.Message{{Instrument: "OLD"}},
	}
	updated, _ := model.Update(signalsMsg{snapshot: newer})
	model = updated.(SignalsTabModel)
	updated, _ = model.Update(signalsMsg{snapshot: older})
	model = updated.(SignalsTabModel)
	if len(model.snapshot.Current) != 0 || model.snapshot.Revision != 2 {
		t.Fatalf("older snapshot restored invalidated signals: %+v", model.snapshot)
	}
}

func TestSignalsTabRefreshAndView(t *testing.T) {
	t.Parallel()

	rm := fakeSignalReadModel{
		messages: []signal.Message{{Type: signal.TypeBuy, Summary: "Buy EURUSD", CreatedAt: time.Unix(1000, 0).UTC()}},
	}
	model := NewSignalsTabModelWithML(rm, nil)

	updated, _ := model.Update(model.refreshCmd()())
	model = updated.(SignalsTabModel)

	if len(model.snapshot.Current) != 1 {
		t.Fatalf("messages len = %d, want 1", len(model.snapshot.Current))
	}
	if got := model.View(); got == "" {
		t.Fatalf("View() empty, want non-empty")
	}
}

func TestSignalsTabTickCmd(t *testing.T) {
	t.Parallel()

	model := NewSignalsTabModelWithML(fakeSignalReadModel{}, nil)
	updated, cmd := model.Update(signalsTickMsg(time.Now()))
	_ = updated.(SignalsTabModel)
	if cmd == nil {
		t.Fatalf("tick cmd = nil, want non-nil")
	}

	// Use a 1ms tick to verify the message type without waiting signalsRefreshInterval.
	msg := tea.Tick(time.Millisecond, func(t time.Time) tea.Msg { return signalsTickMsg(t) })()
	if _, ok := msg.(signalsTickMsg); !ok {
		t.Fatalf("signalsTickCmd did not return signalsTickMsg, got %T", msg)
	}
}

func TestSignalsTabQuitStopsCommands(t *testing.T) {
	t.Parallel()

	model := NewSignalsTabModelWithML(fakeSignalReadModel{}, nil)
	model.quit = true
	updated, cmd := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'x'}})
	_ = updated.(SignalsTabModel)
	if cmd != nil {
		t.Fatalf("cmd = non-nil, want nil")
	}
}

func TestSignalsTabQuitView(t *testing.T) {
	t.Parallel()

	model := NewSignalsTabModelWithML(fakeSignalReadModel{}, nil)
	model.quit = true
	if got := model.View(); got != "" {
		t.Fatalf("View() while quit = %q, want empty", got)
	}
}

func TestSignalsTabNilReadModelRefreshCmd(t *testing.T) {
	t.Parallel()

	model := NewSignalsTabModelWithML(nil, nil)
	msg := model.refreshCmd()()
	sm, ok := msg.(signalsMsg)
	if !ok {
		t.Fatalf("msg type = %T, want signalsMsg", msg)
	}
	if sm.snapshot.Current != nil {
		t.Fatalf("messages = non-nil, want nil for nil readModel")
	}
}

func TestSignalsTabViewWithMessages(t *testing.T) {
	t.Parallel()

	rm := fakeSignalReadModel{
		messages: []signal.Message{
			{Type: signal.TypeBuy, Summary: "Buy VWCE", CreatedAt: time.Unix(1000, 0).UTC()},
			{Type: signal.TypeSell, Summary: "Sell ZPRV", CreatedAt: time.Unix(2000, 0).UTC()},
		},
	}
	model := NewSignalsTabModelWithML(rm, nil)
	updated, _ := model.Update(model.refreshCmd()())
	model = updated.(SignalsTabModel)

	view := model.View()
	if view == "" {
		t.Fatalf("View() = empty, want non-empty")
	}
	// Should contain message count
	if len(model.snapshot.Current) != 2 {
		t.Fatalf("messages = %d, want 2", len(model.snapshot.Current))
	}
}

func TestSignalsDisplayRealHorizonsTogether(t *testing.T) {
	t.Parallel()

	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	message := signal.NewRebalanceMessage(now, "A", 0.8, "increase", 0.3, 0.6, 100, "EUR")
	snapshot := signal.Snapshot{MultiHorizon: true, EvaluatedAt: now, Horizons: []signal.HorizonResult{
		{Name: "1w", Rows: []signal.HorizonRow{
			{Instrument: "A", Available: true, Conviction: 0.8, HasSignal: true, Signal: message},
		}},
		{Name: "1m", Rows: []signal.HorizonRow{
			{Instrument: "A", Available: true, Conviction: 0.2, Status: "No signal"},
			{Instrument: "B", Status: "Unavailable"},
		}},
		{Name: "3y", Rows: []signal.HorizonRow{{Instrument: "A", Available: true, Conviction: -0.3, Status: "Incomplete"}}},
	}}
	model := NewSignalsTabModelWithML(nil, nil)
	model.width, model.height = 140, 20
	model.snapshot = snapshot
	model.rows = signalRows(snapshot, now)
	view := model.View()
	for _, text := range []string{"1w", "1m", "3y", "A", "B", "REBALANCE", "No signal", "Unavailable", "Incomplete"} {
		if !strings.Contains(view, text) {
			t.Fatalf("missing %q: %s", text, view)
		}
	}
	lines := strings.Split(strings.TrimSuffix(view, "\n"), "\n")
	headerDivider := lines[1]
	dividerCount := 0
	for _, line := range lines {
		if line == headerDivider {
			dividerCount++
		}
	}
	if dividerCount != 3 {
		t.Fatalf("divider count = %d, want header plus two period separators: %s", dividerCount, view)
	}
	if strings.Contains(view, "History") || strings.Contains(view, "30y") || model.offset != 0 {
		t.Fatalf("unexpected table: %s", view)
	}
	snapshot.Error = "offline"
	if got := signalRows(snapshot, now)[0].period; got != "1w (error)" {
		t.Fatalf("failed evaluation not marked: %q", got)
	}
}

func TestSignalsHorizonDividersFitViewport(t *testing.T) {
	t.Parallel()

	now := time.Now().UTC()
	snapshot := signal.Snapshot{
		MultiHorizon: true,
		EvaluatedAt:  now,
		Horizons: []signal.HorizonResult{
			{Name: "1w", Rows: []signal.HorizonRow{{Instrument: "A", Status: "No signal"}}},
			{Name: "1m", Rows: []signal.HorizonRow{{Instrument: "B", Status: "No signal"}}},
			{Name: "3m", Rows: []signal.HorizonRow{{Instrument: "C", Status: "No signal"}}},
			{Name: "6m", Rows: []signal.HorizonRow{{Instrument: "D", Status: "No signal"}}},
		},
	}
	model := NewSignalsTabModelWithML(nil, nil)
	model.width, model.height = 100, 7
	model.snapshot = snapshot
	model.rows = signalRows(snapshot, now)
	view := model.View()
	if lines := strings.Count(view, "\n") + 1; lines > model.height {
		t.Fatalf("view has %d lines, viewport fits %d: %s", lines, model.height, view)
	}
	if got, want := model.NavHint(), "3/4 results · ↑/↓ scroll · g top · G bottom"; got != want {
		t.Fatalf("navigation = %q, want %q", got, want)
	}
	updated, _ := model.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune{'G'}})
	model = updated.(SignalsTabModel)
	if model.offset == 0 || !strings.Contains(model.View(), "D") {
		t.Fatalf("bottom navigation did not reach final period: %s", model.View())
	}
}

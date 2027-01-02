package signal

import (
	"sync"
	"time"
)

const maxSignalHistory = 4096

// Snapshot contains the latest successful evaluation and bounded event history.
type Snapshot struct {
	Current      []Message
	History      []Message
	Horizons     []HorizonResult
	MultiHorizon bool
	EvaluatedAt  time.Time
	Error        string
	Revision     uint64
}

// HorizonRow is one instrument's result, distinct from an execution signal.
type HorizonRow struct {
	Instrument   string
	Available    bool
	Conviction   float64
	MarketDataAt time.Time
	Status       string
	Signal       Message
	HasSignal    bool
}

// HorizonResult groups current results for one forecast horizon.
type HorizonResult struct {
	Name string
	Rows []HorizonRow
}

// MemoryDispatcher stores signal messages in memory for Bubble Tea UI consumption.
type MemoryDispatcher struct {
	mu              sync.Mutex
	messages        []Message
	current         []Message
	horizons        []HorizonResult
	multiHorizon    bool
	evaluatedAt     time.Time
	evaluationError string
	revision        uint64
}

// NewMemoryDispatcher creates an empty in-memory signal queue.
func NewMemoryDispatcher() *MemoryDispatcher {
	return &MemoryDispatcher{
		mu:              sync.Mutex{},
		messages:        nil,
		current:         nil,
		horizons:        nil,
		multiHorizon:    false,
		evaluatedAt:     time.Time{},
		evaluationError: "",
		revision:        0,
	}
}

// Dispatch appends one message to the queue.
func (d *MemoryDispatcher) Dispatch(message Message) error {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.appendHistory(message)

	return nil
}

// PublishEvaluation replaces the current signals atomically and records state changes.
func (d *MemoryDispatcher) PublishEvaluation(evaluatedAt time.Time, messages []Message) {
	d.mu.Lock()
	defer d.mu.Unlock()

	previous := make(map[string]Message, len(d.current))
	for i := range d.current {
		previous[d.current[i].Instrument] = d.current[i]
	}

	current := make(map[string]Message, len(messages))
	for i := range messages {
		msg := messages[i]

		existing, ok := current[msg.Instrument]
		if !ok || existing.Type != TypeCorePMCFloorAlert {
			current[msg.Instrument] = msg
		}
	}

	d.current = make([]Message, 0, len(current))
	d.horizons = nil
	d.multiHorizon = false
	// Preserve producer order while selecting at most one result per instrument.
	for i := range messages {
		msg := messages[i]

		selected, ok := current[msg.Instrument]
		if !ok || msg != selected {
			continue
		}

		delete(current, msg.Instrument)

		d.current = append(d.current, msg)
		if old, exists := previous[msg.Instrument]; !exists || !sameSignal(old, msg) {
			d.appendHistory(msg)
		}
	}

	d.evaluatedAt = evaluatedAt
	d.evaluationError = ""
	d.revision++
}

// PublishHorizonEvaluation atomically replaces all results from one cycle.
func (d *MemoryDispatcher) PublishHorizonEvaluation(evaluatedAt time.Time, core []Message, horizons []HorizonResult) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.current = append([]Message(nil), core...)
	d.horizons = cloneHorizons(horizons)
	d.multiHorizon = true
	d.evaluatedAt = evaluatedAt
	d.evaluationError = ""
	d.revision++
}

// EvaluationFailed marks the last successful snapshot as stale.
func (d *MemoryDispatcher) EvaluationFailed(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()

	d.evaluationError = err.Error()
	d.revision++
}

// Snapshot returns independent copies of the latest evaluation and history.
func (d *MemoryDispatcher) Snapshot() Snapshot {
	d.mu.Lock()
	defer d.mu.Unlock()

	return Snapshot{
		Current:      append([]Message(nil), d.current...),
		History:      append([]Message(nil), d.messages...),
		Horizons:     cloneHorizons(d.horizons),
		MultiHorizon: d.multiHorizon,
		EvaluatedAt:  d.evaluatedAt,
		Error:        d.evaluationError,
		Revision:     d.revision,
	}
}

func cloneHorizons(results []HorizonResult) []HorizonResult {
	clone := make([]HorizonResult, len(results))
	for i, result := range results {
		clone[i] = HorizonResult{Name: result.Name, Rows: append([]HorizonRow(nil), result.Rows...)}
	}

	return clone
}

func sameSignal(a, b Message) bool {
	a.CreatedAt = time.Time{}
	b.CreatedAt = time.Time{}

	return a == b
}

// Messages returns a copy of all queued messages.
func (d *MemoryDispatcher) Messages() []Message {
	d.mu.Lock()
	defer d.mu.Unlock()

	clone := make([]Message, len(d.messages))
	copy(clone, d.messages)

	return clone
}

// Drain returns all queued messages and clears the queue.
func (d *MemoryDispatcher) Drain() []Message {
	d.mu.Lock()
	defer d.mu.Unlock()

	clone := make([]Message, len(d.messages))
	copy(clone, d.messages)
	d.messages = nil

	return clone
}

func (d *MemoryDispatcher) appendHistory(message Message) {
	if len(d.messages) == maxSignalHistory {
		copy(d.messages, d.messages[1:])
		d.messages = d.messages[:maxSignalHistory-1]
	}

	d.messages = append(d.messages, message)
}

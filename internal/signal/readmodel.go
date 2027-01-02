package signal

import "time"

type readModel struct {
	dispatcher Dispatcher
}

// ReadModel exposes queued signal messages for TUI consumers.
type ReadModel interface {
	Pending() []Message
	Drain() []Message
	Snapshot() Snapshot
}

// NewReadModel creates a queue read model over a dispatcher.
func NewReadModel(dispatcher Dispatcher) readModel {
	return readModel{dispatcher: dispatcher}
}

func (r readModel) Snapshot() Snapshot {
	if q, ok := r.dispatcher.(interface{ Snapshot() Snapshot }); ok {
		return q.Snapshot()
	}

	return Snapshot{
		Current:      nil,
		History:      nil,
		Horizons:     nil,
		MultiHorizon: false,
		EvaluatedAt:  time.Time{},
		Error:        "signal snapshot unavailable",
		Revision:     0,
	}
}

func (r readModel) Pending() []Message {
	if q, ok := r.dispatcher.(interface{ Messages() []Message }); ok {
		return q.Messages()
	}

	return nil
}

func (r readModel) Drain() []Message {
	if q, ok := r.dispatcher.(interface{ Drain() []Message }); ok {
		return q.Drain()
	}

	return nil
}

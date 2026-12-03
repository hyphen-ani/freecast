package metrics

import (
	"context"
	"slices"
	"sync"
)

// Fake is an in-memory Source for tests. Set its fields before use.
type Fake struct {
	mu sync.Mutex

	// CPUUsage and MemoryUsage are served, filtered by the query's
	// time range and containers.
	CPUUsage    Usage
	MemoryUsage Usage

	// Err, when set, is returned by every method.
	Err error

	// Queries records every query received, for assertions.
	Queries []Query
}

var _ Source = (*Fake)(nil)

// CPU serves CPUUsage.
func (f *Fake) CPU(_ context.Context, q Query) (Usage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.serve(q, f.CPUUsage)
}

// Memory serves MemoryUsage.
func (f *Fake) Memory(_ context.Context, q Query) (Usage, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.serve(q, f.MemoryUsage)
}

// Ping returns Err.
func (f *Fake) Ping(context.Context) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.Err
}

// serve must be called with f.mu held.
func (f *Fake) serve(q Query, all Usage) (Usage, error) {
	f.Queries = append(f.Queries, q)
	if f.Err != nil {
		return nil, f.Err
	}
	out := Usage{}
	for name, samples := range all {
		if len(q.Containers) > 0 && !slices.Contains(q.Containers, name) {
			continue
		}
		for _, s := range samples {
			if !s.Time.Before(q.Start) && !s.Time.After(q.End) {
				out[name] = append(out[name], s)
			}
		}
	}
	return out, nil
}

package recommend

import (
	"math"
	"testing"
	"time"
)

func newCPU(t *testing.T) *Histogram {
	t.Helper()
	h, err := NewHistogram(CPUHistogram)
	if err != nil {
		t.Fatal(err)
	}
	return h
}

// within reports whether got is within rel (relative) of want.
func within(got, want, rel float64) bool {
	return math.Abs(got-want) <= rel*want
}

func TestPercentileUniform(t *testing.T) {
	h := newCPU(t)
	now := time.Now()
	for v := 1; v <= 100; v++ {
		h.Add(float64(v), 1, now)
	}
	if got := h.Percentile(0.5); !within(got, 50, 0.06) {
		t.Errorf("p50 = %.2f, want about 50", got)
	}
	if got := h.Percentile(0.95); !within(got, 95, 0.06) {
		t.Errorf("p95 = %.2f, want about 95", got)
	}
	if got := h.Max(); got != 100 {
		t.Errorf("max = %.2f, want 100", got)
	}
}

func TestPercentileNeverExceedsMax(t *testing.T) {
	h := newCPU(t)
	h.Add(0.3, 1, time.Now())
	if got := h.Percentile(0.95); got != 0.3 {
		t.Errorf("p95 = %v, want 0.3 (capped at the max)", got)
	}
}

func TestEmptyHistogram(t *testing.T) {
	h := newCPU(t)
	if got := h.Percentile(0.95); got != 0 {
		t.Errorf("p95 of empty = %v, want 0", got)
	}
	if got := Confidence(h); got != 0 {
		t.Errorf("confidence of empty = %d, want 0", got)
	}
}

func TestIgnoresBadSamples(t *testing.T) {
	h := newCPU(t)
	now := time.Now()
	h.Add(-1, 1, now)
	h.Add(math.NaN(), 1, now)
	h.Add(math.Inf(1), 1, now)
	h.Add(1, 0, now)
	if !h.IsEmpty() {
		t.Errorf("count = %d, want 0", h.Count())
	}
}

// Old heavy load must fade: a week-old spike should not drive today's p95,
// but it must still show in the undecayed max.
func TestDecayFavoursRecentSamples(t *testing.T) {
	now := time.Now()
	halfLife := 24 * time.Hour
	step := 5 * time.Minute

	decayed := newCPU(t)
	flat := newCPU(t)
	for i := 0; i < 288; i++ {
		recent := now.Add(-time.Duration(i) * step)
		old := now.Add(-7*24*time.Hour - time.Duration(i)*step)

		decayed.Add(0.5, DecayWeight(recent, now, halfLife), recent)
		decayed.Add(2.0, DecayWeight(old, now, halfLife), old)

		flat.Add(0.5, 1, recent)
		flat.Add(2.0, 1, old)
	}

	if got := decayed.Percentile(0.95); got > 0.6 {
		t.Errorf("decayed p95 = %.3f, want close to 0.5", got)
	}
	if got := flat.Percentile(0.95); got != 2.0 {
		t.Errorf("undecayed p95 = %.3f, want 2.0", got)
	}
	if got := decayed.Max(); got != 2.0 {
		t.Errorf("max = %.3f, want 2.0 (max is never decayed)", got)
	}
}

func TestDecayWeight(t *testing.T) {
	now := time.Now()
	day := 24 * time.Hour
	cases := []struct {
		age  time.Duration
		want float64
	}{
		{0, 1},
		{day, 0.5},
		{2 * day, 0.25},
		{-time.Hour, 1}, // future sample
	}
	for _, c := range cases {
		if got := DecayWeight(now.Add(-c.age), now, day); !within(got, c.want, 1e-9) {
			t.Errorf("DecayWeight(age %v) = %v, want %v", c.age, got, c.want)
		}
	}
}

func TestConfidence(t *testing.T) {
	now := time.Now()
	step := 5 * time.Minute
	fill := func(d time.Duration) *Histogram {
		h := newCPU(t)
		for ts := now.Add(-d); ts.Before(now); ts = ts.Add(step) {
			h.Add(0.5, 1, ts)
		}
		return h
	}
	if got := Confidence(fill(72 * time.Hour)); got != 100 {
		t.Errorf("3 days: confidence = %d, want 100", got)
	}
	if got := Confidence(fill(24 * time.Hour)); got < 30 || got > 36 {
		t.Errorf("1 day: confidence = %d, want about 33", got)
	}
	if got := Confidence(fill(time.Hour)); got > 2 {
		t.Errorf("1 hour: confidence = %d, want near 0", got)
	}
}

func TestNewHistogramRejectsBadOptions(t *testing.T) {
	for _, o := range []HistogramOptions{
		{Min: 0, Max: 10, Ratio: 1.05},
		{Min: 10, Max: 1, Ratio: 1.05},
		{Min: 1, Max: 10, Ratio: 1},
	} {
		if _, err := NewHistogram(o); err == nil {
			t.Errorf("NewHistogram(%+v): want an error", o)
		}
	}
}

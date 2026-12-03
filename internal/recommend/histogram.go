package recommend

import (
	"errors"
	"math"
	"time"
)

type HistogramOptions struct {
	Min   float64
	Max   float64
	Ratio float64
}

var (
	CPUHistogram    = HistogramOptions{Min: 0.001, Max: 1000, Ratio: 1.05}
	MemoryHistogram = HistogramOptions{Min: 1 << 20, Max: 1 << 40, Ratio: 1.05}
)

type Histogram struct {
	opts     HistogramOptions
	logRatio float64
	weights  []float64

	total float64
	max   float64
	count int
	first time.Time
	last  time.Time
}

func NewHistogram(opts HistogramOptions) (*Histogram, error) {
	if opts.Min <= 0 || opts.Max <= opts.Min || opts.Ratio <= 1 {
		return nil, errors.New("recommend: histogram needs 0 < Min < Max and Ratio > 1")
	}
	logRatio := math.Log(opts.Ratio)
	n := 2 + int(math.Ceil(math.Log(opts.Max/opts.Min)/logRatio))
	return &Histogram{opts: opts, logRatio: logRatio, weights: make([]float64, n)}, nil
}

// Add records a value observed at time t with the given weight.
// Negative, NaN or infinite values and non-positive weights are ignored.
func (h *Histogram) Add(value, weight float64, t time.Time) {
	if value < 0 || weight <= 0 || math.IsNaN(value) || math.IsInf(value, 0) {
		return
	}
	h.weights[h.bucket(value)] += weight
	h.total += weight
	h.count++
	if value > h.max {
		h.max = value
	}
	if h.count == 1 || t.Before(h.first) {
		h.first = t
	}
	if t.After(h.last) {
		h.last = t
	}
}

// Percentile returns the weighted p-th percentile, p between 0 and 1.
// It returns the upper edge of the matching bucket (the cautious choice),
// capped at the exact maximum. An empty histogram returns 0.
func (h *Histogram) Percentile(p float64) float64 {
	if h.total == 0 {
		return 0
	}
	if p >= 1 {
		return h.max
	}
	threshold := p * h.total
	var cumulative float64
	for i, w := range h.weights {
		if w == 0 {
			continue
		}
		cumulative += w
		if cumulative >= threshold {
			return min(h.upperEdge(i), h.max)
		}
	}
	return h.max
}

func (h *Histogram) Max() float64 {
	return h.max
}

func (h *Histogram) Count() int {
	return h.count
}

func (h *Histogram) Span() time.Duration {
	if h.count == 0 {
		return 0
	}
	return h.last.Sub(h.first)
}

func (h *Histogram) IsEmpty() bool {
	return h.count == 0
}

func (h *Histogram) bucket(v float64) int {
	if v < h.opts.Min {
		return 0
	}
	i := 1 + int(math.Floor(math.Log(v/h.opts.Min)/h.logRatio))
	return min(i, len(h.weights)-1)
}

func (h *Histogram) upperEdge(i int) float64 {
	return h.opts.Min * math.Pow(h.opts.Ratio, float64(i))
}

// DecayWeight returns 2^(-age/halfLife): 1 for a sample taken now,
// 0.5 for one a half-life old. Future samples and a zero half-life give 1.
func DecayWeight(t, now time.Time, halfLife time.Duration) float64 {
	age := now.Sub(t)
	if halfLife <= 0 || age <= 0 {
		return 1
	}
	return math.Exp2(-float64(age) / float64(halfLife))
}

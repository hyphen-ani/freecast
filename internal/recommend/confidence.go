package recommend

import (
	"math"
	"time"
)

const (
	fullConfidenceSpan    = 72 * time.Hour
	fullConfidenceSamples = 288
)

func Confidence(h *Histogram) int32 {
	if h.IsEmpty() {
		return 0
	}
	span := min(1, h.Span().Hours()/fullConfidenceSpan.Hours())
	samples := min(1, float64(h.Count())/fullConfidenceSamples)
	return int32(math.Round(100 * span * samples))
}

package metrics

import (
	"context"
	"crypto/tls"
	"errors"
	"fmt"
	"math"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/prometheus/client_golang/api"
	promv1 "github.com/prometheus/client_golang/api/prometheus/v1"
	"github.com/prometheus/common/model"
)

const maxPointsPerQuery = 10000

type PrometheusConfig struct {
	Address            string
	BearerTokenFile    string
	Headers            map[string]string
	InsecureSkipVerify bool
	Timeout            time.Duration
}

type Prometheus struct {
	api     promv1.API
	timeout time.Duration
}

type authTransport struct {
	next      http.RoundTripper
	tokenFile string
	headers   map[string]string
}

var _ Source = (*Prometheus)(nil)

func NewPrometheus(cfg PrometheusConfig) (*Prometheus, error) {
	if cfg.Address == "" {
		return nil, errors.New("metrics: prometheus address is required")
	}
	if cfg.Timeout <= 0 {
		cfg.Timeout = 30 * time.Second
	}

	base := http.DefaultTransport.(*http.Transport).Clone()
	if cfg.InsecureSkipVerify {
		base.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
	}

	client, err := api.NewClient(api.Config{
		Address: cfg.Address,
		RoundTripper: &authTransport{
			next:      base,
			tokenFile: cfg.BearerTokenFile,
			headers:   cfg.Headers,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("metrics: prometheus client: %w", err)
	}
	return &Prometheus{api: promv1.NewAPI(client), timeout: cfg.Timeout}, nil
}

func (p *Prometheus) CPU(ctx context.Context, q Query) (Usage, error) {
	if err := q.validate(); err != nil {
		return nil, err
	}
	window := q.Step
	if window < time.Minute {
		window = time.Minute
	}
	expr := fmt.Sprintf(`sum by (pod, container) (rate(container_cpu_usage_seconds_total{%s}[%s]))`,
		selector(q), model.Duration(window))
	return p.rangeQuery(ctx, expr, q)
}

// Memory returns per-container working-set memory in bytes.
func (p *Prometheus) Memory(ctx context.Context, q Query) (Usage, error) {
	if err := q.validate(); err != nil {
		return nil, err
	}
	expr := fmt.Sprintf(
		`max by (pod, container) (container_memory_working_set_bytes{%s})`,
		selector(q),
	)
	return p.rangeQuery(ctx, expr, q)
}

// Ping runs a trivial query to check the backend answers.
func (p *Prometheus) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()
	if _, _, err := p.api.Query(ctx, "vector(1)", time.Now()); err != nil {
		return fmt.Errorf("metrics: prometheus ping: %w", err)
	}
	return nil
}

func (t *authTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for k, v := range t.headers {
		req.Header.Set(k, v)
	}
	if t.tokenFile != "" {
		token, err := os.ReadFile(t.tokenFile)
		if err != nil {
			return nil, fmt.Errorf("metrics: read bearer token: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	}
	return t.next.RoundTrip(req)
}

func selector(q Query) string {
	parts := []string{
		fmt.Sprintf("namespace=%q", q.Namespace),
		fmt.Sprintf("pod=~%q", q.PodPattern),
		`container!=""`,    // drop pod-level cgroup aggregates
		`container!="POD"`, // drop the pause container
	}
	if len(q.Containers) > 0 {
		names := make([]string, len(q.Containers))
		for i, c := range q.Containers {
			names[i] = regexp.QuoteMeta(c)
		}
		parts = append(parts, fmt.Sprintf("container=~%q", strings.Join(names, "|")))
	}
	return strings.Join(parts, ", ")
}

func (p *Prometheus) rangeQuery(ctx context.Context, expr string, q Query) (Usage, error) {
	usage := Usage{}
	chunk := q.Step * (maxPointsPerQuery - 1)
	for start := q.Start; !start.After(q.End); {
		end := start.Add(chunk)
		if end.After(q.End) {
			end = q.End
		}
		if err := p.queryChunk(ctx, expr, start, end, q.Step, usage); err != nil {
			return nil, err
		}
		start = end.Add(q.Step) // next chunk starts one step later: no duplicate points
	}
	return usage, nil
}

func (p *Prometheus) queryChunk(ctx context.Context, expr string, start, end time.Time, step time.Duration, into Usage) error {
	ctx, cancel := context.WithTimeout(ctx, p.timeout)
	defer cancel()

	val, _, err := p.api.QueryRange(ctx, expr, promv1.Range{Start: start, End: end, Step: step})
	if err != nil {
		return fmt.Errorf("metrics: prometheus query %q: %w", expr, err)
	}
	matrix, ok := val.(model.Matrix)
	if !ok {
		return fmt.Errorf("metrics: prometheus query %q: expected a matrix, got %s", expr, val.Type())
	}
	for _, series := range matrix {
		name := string(series.Metric["container"])
		for _, pt := range series.Values {
			v := float64(pt.Value)
			if math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			into[name] = append(into[name], Sample{Time: pt.Timestamp.Time(), Value: v})
		}
	}
	return nil
}

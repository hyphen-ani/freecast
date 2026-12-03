package metrics

import (
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Two pods of Deployment "demo"; container "app" in both, a sidecar in one.
const matrixBody = `{"status":"success","data":{"resultType":"matrix","result":[
 {"metric":{"pod":"demo-7d9f8c6b5-x2k4p","container":"app"},"values":[[1700000000,"0.25"],[1700000300,"0.30"]]},
 {"metric":{"pod":"demo-7d9f8c6b5-qw8zt","container":"app"},"values":[[1700000000,"0.20"]]},
 {"metric":{"pod":"demo-7d9f8c6b5-x2k4p","container":"istio-proxy"},"values":[[1700000000,"0.05"]]}
]}}`

const emptyMatrix = `{"status":"success","data":{"resultType":"matrix","result":[]}}`

func TestPodPattern(t *testing.T) {
	cases := []struct {
		kind, name, pod string
		want            bool
	}{
		{"Deployment", "demo", "demo-7d9f8c6b5-x2k4p", true},
		{"Deployment", "demo", "demo-gateway-7d9f8c6b5-x2k4p", false}, // another Deployment
		{"StatefulSet", "db", "db-0", true},
		{"StatefulSet", "db", "db-backup-0", false},
		{"DaemonSet", "agent", "agent-x2k4p", true},
		{"DaemonSet", "agent", "agent-x2k4p-extra", false},
	}
	for _, c := range cases {
		p, err := PodPattern(c.kind, c.name)
		if err != nil {
			t.Fatal(err)
		}
		re := regexp.MustCompile("^(?:" + p + ")$") // anchored, as Prometheus does
		if got := re.MatchString(c.pod); got != c.want {
			t.Errorf("PodPattern(%s, %s) on %q = %v, want %v", c.kind, c.name, c.pod, got, c.want)
		}
	}
	if _, err := PodPattern("CronJob", "x"); err == nil {
		t.Error("want an error for an unsupported kind")
	}
}

func TestPrometheusCPU(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Errorf("parse form: %v", err)
			return
		}
		gotQuery = r.Form.Get("query")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(matrixBody))
	}))
	defer srv.Close()

	p, err := NewPrometheus(PrometheusConfig{Address: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	pattern, _ := PodPattern("Deployment", "demo")
	start := time.Unix(1700000000, 0)

	usage, err := p.CPU(context.Background(), Query{
		Namespace:  "shop",
		PodPattern: pattern,
		Start:      start,
		End:        start.Add(5 * time.Minute),
		Step:       5 * time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}

	for _, want := range []string{
		"container_cpu_usage_seconds_total",
		`namespace="shop"`,
		`pod=~"demo-[a-z0-9]{1,10}-[a-z0-9]{5}"`,
		`container!="POD"`,
		"[5m]",
	} {
		if !strings.Contains(gotQuery, want) {
			t.Errorf("query %q is missing %q", gotQuery, want)
		}
	}
	if n := len(usage["app"]); n != 3 {
		t.Errorf("app samples = %d, want 3 (merged across both pods)", n)
	}
	if n := len(usage["istio-proxy"]); n != 1 {
		t.Errorf("istio-proxy samples = %d, want 1", n)
	}
}

func TestPrometheusChunksLongRanges(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(emptyMatrix))
	}))
	defer srv.Close()

	p, err := NewPrometheus(PrometheusConfig{Address: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Unix(1700000000, 0)

	// 8 days at 1m = 11,520 points: must be split into 2 requests.
	_, err = p.Memory(context.Background(), Query{
		Namespace:  "shop",
		PodPattern: "demo-.*",
		Start:      start,
		End:        start.Add(8 * 24 * time.Hour),
		Step:       time.Minute,
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := calls.Load(); got != 2 {
		t.Errorf("requests = %d, want 2", got)
	}
}

func TestQueryValidation(t *testing.T) {
	p, _ := NewPrometheus(PrometheusConfig{Address: "http://unused"})
	now := time.Now()
	_, err := p.CPU(context.Background(), Query{Namespace: "shop", PodPattern: "x", Start: now, End: now, Step: time.Minute})
	if err == nil {
		t.Error("want an error when end is not after start")
	}
}

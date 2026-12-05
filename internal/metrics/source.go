package metrics

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"time"
)

type Sample struct {
	Time  time.Time
	Value float64
}
type Usage map[string][]Sample

type Query struct {
	Namespace  string
	PodPattern string
	Containers []string
	Start, End time.Time
	Step       time.Duration
}

type Source interface {
	CPU(ctx context.Context, q Query) (Usage, error)
	Memory(ctx context.Context, q Query) (Usage, error)
	Ping(ctx context.Context) error
}

// PodPattern returns a regex for the pod names a controller of the given
// kind creates for a workload. It works for pods that no longer exist,
// which a label selector cannot do.

func PodPattern(kind, name string) (string, error) {
	n := regexp.QuoteMeta(name)
	switch kind {
	case "Deployment":
		return n + `-[a-z0-9]{1,10}-[a-z0-9]{5}`, nil
	case "StatefulSet":
		return n + `-[0-9]+`, nil
	case "DaemonSet":
		return n + `-[a-z0-9]{5}`, nil
	default:
		return "", fmt.Errorf("metrics: unsupported workload kind %q", kind)
	}
}

func (q Query) validate() error {
	switch {
	case q.Namespace == "":
		return errors.New("metrics: query namespace is empty")
	case q.PodPattern == "":
		return errors.New("metrics: query pod pattern is empty")
	case q.Step <= 0:
		return errors.New("metrics: query step must be positive")
	case !q.End.After(q.Start):
		return errors.New("metrics: query end must be after start")
	}
	return nil
}

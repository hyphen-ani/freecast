package recommend

import (
	"fmt"
	"path"
	"strconv"
	"strings"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

const mi = 1 << 20

const (
	// jvmDefaultHeapPercent is the JVM's own MaxRAMPercentage default in a container.
	jvmDefaultHeapPercent = 25.0
	jvmDefaultMetaspace   = 128 * mi
	// jvmNativeRatio covers thread stacks, code cache, GC structures and direct buffers.
	jvmNativeRatio = 0.25
	jvmMinNative   = 64 * mi
	// goOverheadRatio covers memory GOMEMLIMIT does not count: cgo, OS buffers, the binary.
	goOverheadRatio = 0.10
)

var jvmEnvVars = []string{"JAVA_TOOL_OPTIONS", "JDK_JAVA_OPTIONS", "JAVA_OPTS"}
var jvmImageHints = []string{"openjdk", "temurin", "corretto", "zulu", "graalvm", "jdk", "jre", "java"}

type MemoryFloor struct {
	Runtime autoscalingv1alpha1.Runtime
	Bytes   int64
	Reason  string
}

type jvmFlags struct {
	maxHeap       int64
	maxMetaspace  int64
	maxRAMPercent float64
}

// Helpers

func parseJVMFlags(tokens []string) jvmFlags {
	var f jvmFlags
	for _, tok := range tokens {
		switch {
		case strings.HasPrefix(tok, "-Xmx"):
			if v, err := parseJVMSize(strings.TrimPrefix(tok, "-Xmx")); err == nil {
				f.maxHeap = v
			}
		case strings.HasPrefix(tok, "-XX:MaxHeapSize="):
			if v, err := parseJVMSize(strings.TrimPrefix(tok, "-XX:MaxHeapSize=")); err == nil {
				f.maxHeap = v
			}
		case strings.HasPrefix(tok, "-XX:MaxRAMPercentage="):
			if v, err := strconv.ParseFloat(strings.TrimPrefix(tok, "-XX:MaxRAMPercentage="), 64); err == nil && v > 0 && v <= 100 {
				f.maxRAMPercent = v
			}
		case strings.HasPrefix(tok, "-XX:MaxMetaspaceSize="):
			if v, err := parseJVMSize(strings.TrimPrefix(tok, "-XX:MaxMetaspaceSize=")); err == nil {
				f.maxMetaspace = v
			}
		}
	}
	return f
}
func jvmTokens(c corev1.Container) []string {
	env := literalEnv(c)
	var tokens []string
	for _, k := range jvmEnvVars {
		tokens = append(tokens, fields(env[k])...)
	}
	tokens = append(tokens, commandTokens(c)...)
	return append(tokens, fields(env["_JAVA_OPTIONS"])...)
}
func commandTokens(c corev1.Container) []string {
	tokens := make([]string, 0, len(c.Command)+len(c.Args))
	for _, s := range append(append([]string{}, c.Command...), c.Args...) {
		tokens = append(tokens, fields(s)...)
	}
	return tokens
}
func literalEnv(c corev1.Container) map[string]string {
	env := make(map[string]string, len(c.Env))
	for _, e := range c.Env {
		env[e.Name] = e.Value
	}
	return env
}
func fields(s string) []string {
	out := strings.Fields(s)
	for i := range out {
		out[i] = strings.Trim(out[i], `"'`)
	}
	return out
}
func parseJVMSize(s string) (int64, error) {
	if s == "" {
		return 0, fmt.Errorf("empty JVM size")
	}
	mult := int64(1)
	switch s[len(s)-1] {
	case 'k', 'K':
		mult = 1 << 10
	case 'm', 'M':
		mult = 1 << 20
	case 'g', 'G':
		mult = 1 << 30
	case 't', 'T':
		mult = 1 << 40
	}
	if mult > 1 {
		s = s[:len(s)-1]
	}
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid JVM size %q", s)
	}
	return n * mult, nil
}
func parseGoSize(s string) (int64, error) {
	units := []struct {
		suffix string
		mult   int64
	}{{"TiB", 1 << 40}, {"GiB", 1 << 30}, {"MiB", 1 << 20}, {"KiB", 1 << 10}, {"B", 1}}

	mult := int64(1)
	for _, u := range units {
		if rest, ok := strings.CutSuffix(s, u.suffix); ok {
			s, mult = rest, u.mult
			break
		}
	}
	n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil || n <= 0 {
		return 0, fmt.Errorf("invalid Go memory size %q", s)
	}
	return n * mult, nil
}
func ceilMiB(b int64) int64      { return (b + mi - 1) / mi * mi }
func formatBytes(b int64) string { return resource.NewQuantity(b, resource.BinarySI).String() }

func MemoryFloorFor(c corev1.Container, configured autoscalingv1alpha1.Runtime) MemoryFloor {
	rt := configured
	if rt == "" || rt == autoscalingv1alpha1.RuntimeAuto {
		rt = DetectRuntime(c)
	}
	switch rt {
	case autoscalingv1alpha1.RuntimeJVM:
		return jvmFloor(c)
	case autoscalingv1alpha1.RuntimeGo:
		return goFloor(c)
	default:
		return MemoryFloor{Runtime: autoscalingv1alpha1.RuntimeNone, Reason: "no runtime memory model applies"}

	}
}

func DetectRuntime(c corev1.Container) autoscalingv1alpha1.Runtime {
	env := literalEnv(c)
	for _, k := range []string{"JAVA_TOOL_OPTIONS", "JDK_JAVA_OPTIONS", "JAVA_OPTS", "_JAVA_OPTIONS", "JAVA_HOME"} {
		if _, ok := env[k]; ok {
			return autoscalingv1alpha1.RuntimeJVM
		}
	}
	for _, tok := range commandTokens(c) {
		if path.Base(tok) == "java" || tok == "-jar" {
			return autoscalingv1alpha1.RuntimeJVM
		}
	}
	image := strings.ToLower(c.Image)
	for _, hint := range jvmImageHints {
		if strings.Contains(image, hint) {
			return autoscalingv1alpha1.RuntimeJVM
		}
	}
	for _, k := range []string{"GOMEMLIMIT", "GOGC"} {
		if _, ok := env[k]; ok {
			return autoscalingv1alpha1.RuntimeGo
		}
	}
	return autoscalingv1alpha1.RuntimeNone

}

func jvmFloor(c corev1.Container) MemoryFloor {
	f := parseJVMFlags(jvmTokens(c))
	limit := c.Resources.Limits.Memory().Value()

	var heap int64
	var source string
	switch {
	case f.maxHeap > 0:
		heap, source = f.maxHeap, "-Xmx"
	case limit > 0:
		pct, from := f.maxRAMPercent, "-XX:MaxRAMPercentage"
		if pct <= 0 {
			pct, from = jvmDefaultHeapPercent, "JVM default"
		}
		heap = int64(float64(limit) * pct / 100)
		source = fmt.Sprintf("%s %g%% of limit %s", from, pct, formatBytes(limit))
	default:
		return MemoryFloor{
			Runtime: autoscalingv1alpha1.RuntimeJVM,
			Reason:  "JVM without -Xmx or a memory limit sizes its heap from node memory, so no floor applies",
		}
	}

	metaspace := f.maxMetaspace
	if metaspace <= 0 {
		metaspace = jvmDefaultMetaspace
	}
	native := max(int64(float64(heap)*jvmNativeRatio), int64(jvmMinNative))
	floor := ceilMiB(heap + metaspace + native)

	return MemoryFloor{
		Runtime: autoscalingv1alpha1.RuntimeJVM,
		Bytes:   floor,
		Reason: fmt.Sprintf("JVM heap %s (%s) + metaspace %s + native %s = %s",
			formatBytes(heap), source, formatBytes(metaspace), formatBytes(native), formatBytes(floor)),
	}
}
func goFloor(c corev1.Container) MemoryFloor {
	v, ok := literalEnv(c)["GOMEMLIMIT"]
	switch {
	case !ok || v == "":
		return MemoryFloor{Runtime: autoscalingv1alpha1.RuntimeGo, Reason: "Go runtime without a literal GOMEMLIMIT, so no floor applies"}
	case strings.EqualFold(v, "off"):
		return MemoryFloor{Runtime: autoscalingv1alpha1.RuntimeGo, Reason: "GOMEMLIMIT is off, so no floor applies"}
	}
	limit, err := parseGoSize(v)
	if err != nil {
		return MemoryFloor{Runtime: autoscalingv1alpha1.RuntimeGo, Reason: fmt.Sprintf("cannot parse GOMEMLIMIT %q, so no floor applies", v)}
	}
	floor := ceilMiB(int64(float64(limit) * (1 + goOverheadRatio)))
	return MemoryFloor{
		Runtime: autoscalingv1alpha1.RuntimeGo,
		Bytes:   floor,
		Reason:  fmt.Sprintf("GOMEMLIMIT %s + 10%% overhead = %s", formatBytes(limit), formatBytes(floor)),
	}
}

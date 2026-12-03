package recommend

import (
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"

	autoscalingv1alpha1 "github.com/hyphen-ani/freecast/api/v1alpha1"
)

const (
	jvm  = autoscalingv1alpha1.RuntimeJVM
	gort = autoscalingv1alpha1.RuntimeGo
	none = autoscalingv1alpha1.RuntimeNone
	auto = autoscalingv1alpha1.RuntimeAuto
)

func container(image string, command, args []string, env map[string]string, limit string) corev1.Container {
	c := corev1.Container{Name: "app", Image: image, Command: command, Args: args}
	for k, v := range env {
		c.Env = append(c.Env, corev1.EnvVar{Name: k, Value: v})
	}
	if limit != "" {
		c.Resources.Limits = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse(limit)}
	}
	return c
}

func TestMemoryFloorFor(t *testing.T) {
	cases := []struct {
		name       string
		c          corev1.Container
		configured autoscalingv1alpha1.Runtime
		wantRT     autoscalingv1alpha1.Runtime
		wantFloor  string // "" means no floor
	}{
		{
			name:   "Xmx on the command line: 1024 + 128 + 256",
			c:      container("eclipse-temurin:21", nil, []string{"-Xmx1g", "-jar", "app.jar"}, nil, ""),
			wantRT: jvm, wantFloor: "1408Mi",
		},
		{
			name:   "MaxRAMPercentage 75 of a 2Gi limit: 1536 + 128 + 384",
			c:      container("acme/api:1.0", nil, nil, map[string]string{"JAVA_TOOL_OPTIONS": "-XX:MaxRAMPercentage=75"}, "2Gi"),
			wantRT: jvm, wantFloor: "2048Mi",
		},
		{
			name:   "JVM default 25 percent of a 1Gi limit: 256 + 128 + 64",
			c:      container("openjdk:17", nil, nil, nil, "1Gi"),
			wantRT: jvm, wantFloor: "448Mi",
		},
		{
			name:   "JVM without Xmx or limit has no safe floor",
			c:      container("openjdk:17", nil, nil, nil, ""),
			wantRT: jvm, wantFloor: "",
		},
		{
			name:   "command line Xmx overrides JAVA_TOOL_OPTIONS: 2048 + 128 + 512",
			c:      container("temurin", nil, []string{"-Xmx2g"}, map[string]string{"JAVA_TOOL_OPTIONS": "-Xmx512m"}, ""),
			wantRT: jvm, wantFloor: "2688Mi",
		},
		{
			name: "_JAVA_OPTIONS overrides everything",
			c: container("temurin", nil, []string{"-Xmx2g"},
				map[string]string{"JAVA_TOOL_OPTIONS": "-Xmx512m", "_JAVA_OPTIONS": "-Xmx1g"}, ""),
			wantRT: jvm, wantFloor: "1408Mi",
		},
		{
			name:   "shell wrapper is understood: 768 + 128 + 192",
			c:      container("alpine:3", []string{"sh", "-c", "java -Xmx768m -jar app.jar"}, nil, nil, ""),
			wantRT: jvm, wantFloor: "1088Mi",
		},
		{
			name:   "custom metaspace: 1024 + 256 + 256",
			c:      container("temurin", nil, []string{"-Xmx1g", "-XX:MaxMetaspaceSize=256m"}, nil, ""),
			wantRT: jvm, wantFloor: "1536Mi",
		},
		{
			name:   "GOMEMLIMIT 512MiB plus 10 percent, rounded up",
			c:      container("ghcr.io/acme/api", nil, nil, map[string]string{"GOMEMLIMIT": "512MiB"}, ""),
			wantRT: gort, wantFloor: "564Mi",
		},
		{
			name:   "GOMEMLIMIT off",
			c:      container("ghcr.io/acme/api", nil, nil, map[string]string{"GOMEMLIMIT": "off"}, ""),
			wantRT: gort, wantFloor: "",
		},
		{
			name:       "runtime none overrides detection",
			c:          container("temurin", nil, []string{"-Xmx1g"}, nil, ""),
			configured: none,
			wantRT:     none, wantFloor: "",
		},
		{
			name:       "runtime jvm forced without any hint",
			c:          container("acme/api", nil, []string{"-Xmx1g"}, nil, ""),
			configured: jvm,
			wantRT:     jvm, wantFloor: "1408Mi",
		},
		{
			name:   "plain nginx",
			c:      container("nginx:1.27", nil, nil, nil, "256Mi"),
			wantRT: none, wantFloor: "",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			configured := tc.configured
			if configured == "" {
				configured = auto
			}
			got := MemoryFloorFor(tc.c, configured)

			if got.Runtime != tc.wantRT {
				t.Errorf("runtime = %q, want %q", got.Runtime, tc.wantRT)
			}
			var want int64
			if tc.wantFloor != "" {
				q := resource.MustParse(tc.wantFloor)
				want = q.Value()
			}
			if got.Bytes != want {
				t.Errorf("floor = %s, want %s (reason: %s)", formatBytes(got.Bytes), tc.wantFloor, got.Reason)
			}
			if got.Reason == "" {
				t.Error("reason is empty")
			}
		})
	}
}

func TestFloorReasonIsReadable(t *testing.T) {
	got := MemoryFloorFor(container("temurin", nil, []string{"-Xmx1g"}, nil, ""), auto)
	want := "JVM heap 1Gi (-Xmx) + metaspace 128Mi + native 256Mi = 1408Mi"
	if got.Reason != want {
		t.Errorf("reason = %q\nwant     %q", got.Reason, want)
	}
}

func TestParseSizes(t *testing.T) {
	jvmCases := map[string]int64{"512m": 512 * mi, "2G": 2048 * mi, "1024k": 1 << 20, "1048576": 1 << 20}
	for in, want := range jvmCases {
		if got, err := parseJVMSize(in); err != nil || got != want {
			t.Errorf("parseJVMSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	goCases := map[string]int64{"512MiB": 512 * mi, "2GiB": 2048 * mi, "1048576": 1 << 20, "1024KiB": 1 << 20}
	for in, want := range goCases {
		if got, err := parseGoSize(in); err != nil || got != want {
			t.Errorf("parseGoSize(%q) = %d, %v; want %d", in, got, err, want)
		}
	}
	for _, bad := range []string{"", "abc", "-1g", "1.5g"} {
		if _, err := parseJVMSize(bad); err == nil {
			t.Errorf("parseJVMSize(%q): want an error", bad)
		}
	}
}

func TestJVMWithoutLimitExplainsWhy(t *testing.T) {
	got := MemoryFloorFor(container("openjdk:17", nil, nil, nil, ""), auto)
	if !strings.Contains(got.Reason, "node memory") {
		t.Errorf("reason %q should explain that the heap follows node memory", got.Reason)
	}
}

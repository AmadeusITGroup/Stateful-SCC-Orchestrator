package webhook

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ============================================================================
// ExtractPodContext
// ============================================================================

func TestExtractPodContext_BasicPod(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "my-app-pod",
			Namespace: "production",
			Labels: map[string]string{
				"app": "my-app",
			},
			Annotations: map[string]string{
				sccAnnotationKey: "anyuid",
			},
		},
		Spec: corev1.PodSpec{
			ServiceAccountName: "my-app-sa",
		},
	}

	ctx := ExtractPodContext(pod, "production")

	if ctx.PodName != "my-app-pod" {
		t.Errorf("PodName = %q, want %q", ctx.PodName, "my-app-pod")
	}
	if ctx.Namespace != "production" {
		t.Errorf("Namespace = %q, want %q", ctx.Namespace, "production")
	}
	if ctx.CurrentSCC != "anyuid" {
		t.Errorf("CurrentSCC = %q, want %q", ctx.CurrentSCC, "anyuid")
	}
	if ctx.ServiceAccount != "my-app-sa" {
		t.Errorf("ServiceAccount = %q, want %q", ctx.ServiceAccount, "my-app-sa")
	}
	if ctx.DeploymentPhase != "stable" {
		t.Errorf("DeploymentPhase = %q, want %q (default)", ctx.DeploymentPhase, "stable")
	}
	if ctx.Labels["app"] != "my-app" {
		t.Errorf("Labels[app] = %q, want %q", ctx.Labels["app"], "my-app")
	}
}

func TestExtractPodContext_DefaultServiceAccount(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "test-pod"},
		Spec:       corev1.PodSpec{},
	}

	ctx := ExtractPodContext(pod, "default")
	if ctx.ServiceAccount != "default" {
		t.Errorf("ServiceAccount = %q, want %q", ctx.ServiceAccount, "default")
	}
}

func TestExtractPodContext_DeploymentPhaseFromLabel(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "canary-pod",
			Labels: map[string]string{
				"deployment-phase": "canary",
			},
		},
		Spec: corev1.PodSpec{ServiceAccountName: "default"},
	}

	ctx := ExtractPodContext(pod, "default")
	if ctx.DeploymentPhase != "canary" {
		t.Errorf("DeploymentPhase = %q, want %q", ctx.DeploymentPhase, "canary")
	}
}

func TestExtractPodContext_DeploymentPhaseFromTrackLabel(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "track-pod",
			Labels: map[string]string{
				"track": "preview",
			},
		},
		Spec: corev1.PodSpec{ServiceAccountName: "default"},
	}

	ctx := ExtractPodContext(pod, "default")
	if ctx.DeploymentPhase != "preview" {
		t.Errorf("DeploymentPhase = %q, want %q", ctx.DeploymentPhase, "preview")
	}
}

func TestExtractPodContext_DeploymentPhaseFromAnnotation(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "annotated-pod",
			Annotations: map[string]string{
				"scc.poc/deployment-phase": "blue-green",
			},
		},
		Spec: corev1.PodSpec{ServiceAccountName: "default"},
	}

	ctx := ExtractPodContext(pod, "default")
	if ctx.DeploymentPhase != "blue-green" {
		t.Errorf("DeploymentPhase = %q, want %q", ctx.DeploymentPhase, "blue-green")
	}
}

func TestExtractPodContext_TelemetrySignals(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "telemetry-pod",
			Annotations: map[string]string{
				"scc.poc/cpu-utilisation-tier": "high",
				"scc.poc/memory-pressure":      "low",
				"scc.poc/request-rate-class":   "medium",
				"unrelated-annotation":         "ignored",
			},
		},
		Spec: corev1.PodSpec{ServiceAccountName: "default"},
	}

	ctx := ExtractPodContext(pod, "default")

	if len(ctx.TelemetrySignals) != 3 {
		t.Errorf("len(TelemetrySignals) = %d, want 3", len(ctx.TelemetrySignals))
	}
	if ctx.TelemetrySignals["scc.poc/cpu-utilisation-tier"] != "high" {
		t.Errorf("cpu-utilisation-tier = %q, want %q",
			ctx.TelemetrySignals["scc.poc/cpu-utilisation-tier"], "high")
	}
}

func TestExtractPodContext_NoAnnotations(t *testing.T) {
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{Name: "bare-pod"},
		Spec:       corev1.PodSpec{},
	}

	ctx := ExtractPodContext(pod, "default")
	if ctx.CurrentSCC != "" {
		t.Errorf("CurrentSCC = %q, want empty", ctx.CurrentSCC)
	}
	if len(ctx.TelemetrySignals) != 0 {
		t.Errorf("len(TelemetrySignals) = %d, want 0", len(ctx.TelemetrySignals))
	}
}

// ============================================================================
// MatchesLabels
// ============================================================================

func TestMatchesLabels(t *testing.T) {
	tests := []struct {
		name      string
		podLabels map[string]string
		required  map[string]string
		want      bool
	}{
		{
			name:      "empty selector matches everything",
			podLabels: map[string]string{"app": "web"},
			required:  map[string]string{},
			want:      true,
		},
		{
			name:      "nil selector matches everything",
			podLabels: map[string]string{"app": "web"},
			required:  nil,
			want:      true,
		},
		{
			name:      "exact match",
			podLabels: map[string]string{"app": "web", "env": "prod"},
			required:  map[string]string{"app": "web"},
			want:      true,
		},
		{
			name:      "all labels must match",
			podLabels: map[string]string{"app": "web", "env": "prod"},
			required:  map[string]string{"app": "web", "env": "prod"},
			want:      true,
		},
		{
			name:      "missing label",
			podLabels: map[string]string{"app": "web"},
			required:  map[string]string{"app": "web", "env": "prod"},
			want:      false,
		},
		{
			name:      "wrong value",
			podLabels: map[string]string{"app": "web"},
			required:  map[string]string{"app": "api"},
			want:      false,
		},
		{
			name:      "nil pod labels",
			podLabels: nil,
			required:  map[string]string{"app": "web"},
			want:      false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := MatchesLabels(tt.podLabels, tt.required)
			if got != tt.want {
				t.Errorf("MatchesLabels() = %v, want %v", got, tt.want)
			}
		})
	}
}

// ============================================================================
// Decision struct
// ============================================================================

func TestDecision_Fields(t *testing.T) {
	d := Decision{
		ShouldMutate: true,
		CurrentSCC:   "anyuid",
		TargetSCC:    "restricted",
		Reason:       "Active migration approved by governance",
	}

	if !d.ShouldMutate {
		t.Error("ShouldMutate should be true")
	}
	if d.CurrentSCC != "anyuid" {
		t.Errorf("CurrentSCC = %q, want %q", d.CurrentSCC, "anyuid")
	}
	if d.TargetSCC != "restricted" {
		t.Errorf("TargetSCC = %q, want %q", d.TargetSCC, "restricted")
	}
}

// ============================================================================
// PodContext struct
// ============================================================================

func TestPodContext_Fields(t *testing.T) {
	ctx := PodContext{
		PodName:         "test-pod",
		Namespace:       "default",
		CurrentSCC:      "anyuid",
		ServiceAccount:  "my-sa",
		DeploymentPhase: "canary",
		TelemetrySignals: map[string]string{
			"scc.poc/cpu-utilisation-tier": "low",
		},
		Labels: map[string]string{"app": "test"},
	}

	if ctx.PodName != "test-pod" {
		t.Errorf("PodName = %q, want %q", ctx.PodName, "test-pod")
	}
	if ctx.ServiceAccount != "my-sa" {
		t.Errorf("ServiceAccount = %q, want %q", ctx.ServiceAccount, "my-sa")
	}
	if len(ctx.TelemetrySignals) != 1 {
		t.Errorf("len(TelemetrySignals) = %d, want 1", len(ctx.TelemetrySignals))
	}
}

// ============================================================================
// NewDecisionEngine
// ============================================================================

func TestNewDecisionEngine(t *testing.T) {
	engine := NewDecisionEngine(nil)
	if engine == nil {
		t.Fatal("NewDecisionEngine returned nil")
	}
}

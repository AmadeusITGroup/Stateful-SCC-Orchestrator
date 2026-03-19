// ============================================================================
// Package webhook — Decision Engine
//
// The Decision Engine is the brain of the admission webhook. It evaluates
// whether an incoming pod should have its SCC annotation mutated based on:
//
//   1. Whether there is an active SCCMigrationPlan for the pod's namespace.
//   2. Whether the Governance API approves the mutation.
//   3. Whether the pod matches any workload selectors in the plan.
//
// Context Extraction (Patent Section 2.1.3):
//   The engine extracts runtime context attributes of the pod including:
//   - Annotations (SCC annotation, migration labels)
//   - Service account metadata
//   - Deployment phase
//   - Telemetry signals (resource utilisation hints from annotations)
//
// Decision Flow:
//
//   Pod Admission Request
//       │
//       ├── Extract runtime context (annotations, service account, telemetry)
//       │
//       ├── Is there an active migration for this namespace?
//       │       NO  → Allow unchanged
//       │       YES ↓
//       ├── Does the pod match the migration's workload selectors?
//       │       NO  → Allow unchanged
//       │       YES ↓
//       ├── Does Governance API approve the SCC mutation?
//       │       NO  → Allow unchanged (fail-open)
//       │       YES ↓
//       └── MUTATE: Set SCC annotation to target SCC + reconcile security context
// ============================================================================
package webhook

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/log"

	governance "github.com/scc-orchestration/scc-poc/pkg/governance"
)

// ============================================================================
// Decision Result
// ============================================================================

// Decision represents the outcome of the decision engine's evaluation.
type Decision struct {
	// ShouldMutate is true if the pod's SCC annotation should be changed.
	ShouldMutate bool

	// CurrentSCC is the pod's current SCC (from annotations).
	CurrentSCC string

	// TargetSCC is the SCC the pod should be mutated to.
	TargetSCC string

	// Reason is a human-readable explanation of the decision.
	Reason string
}

// ============================================================================
// Pod Runtime Context (Patent Section 2.1.3)
// ============================================================================

// PodContext captures the runtime context attributes extracted from a pod
// during admission. Per the patent: "Extracts runtime context attributes of
// the pod, such as annotations, service account, deployment phase, and
// telemetry signals."
type PodContext struct {
	// PodName is the name of the pod being admitted.
	PodName string

	// Namespace is the pod's namespace.
	Namespace string

	// CurrentSCC is the SCC annotation value on the pod.
	CurrentSCC string

	// ServiceAccount is the service account assigned to the pod.
	// Used for fine-grained SCC enforcement without namespace labels (Claim 2).
	ServiceAccount string

	// DeploymentPhase is the inferred deployment phase (e.g. "canary", "stable").
	// Extracted from pod labels or annotations.
	DeploymentPhase string

	// TelemetrySignals holds telemetry hints extracted from pod annotations.
	// Examples: CPU utilisation tier, memory pressure, request rate class.
	// These inform risk-aware SCC selection per patent Claim 2.
	TelemetrySignals map[string]string

	// Labels are the pod's labels for workload selector matching.
	Labels map[string]string
}

// ============================================================================
// Decision Engine
// ============================================================================

// DecisionEngine evaluates whether a pod should have its SCC mutated.
type DecisionEngine struct {
	// governanceClient is used to check admission policies in real-time.
	governanceClient *governance.Client
}

// NewDecisionEngine creates a new decision engine with the given governance client.
func NewDecisionEngine(govClient *governance.Client) *DecisionEngine {
	return &DecisionEngine{
		governanceClient: govClient,
	}
}

// ============================================================================
// Context Extraction (Patent Section 2.1.3)
// ============================================================================

// ExtractPodContext gathers runtime context attributes from the pod.
// This implements the patent's "Context Extraction" step where the webhook
// extracts "annotations, service account, deployment phase, and telemetry
// signals" for use in SCC version selection.
func ExtractPodContext(pod *corev1.Pod, namespace string) *PodContext {
	ctx := &PodContext{
		PodName:          pod.Name,
		Namespace:        namespace,
		Labels:           pod.Labels,
		TelemetrySignals: make(map[string]string),
	}

	// --- Extract SCC from annotations ---
	if pod.Annotations != nil {
		ctx.CurrentSCC = pod.Annotations[sccAnnotationKey]
	}

	// --- Extract service account (Claim 2: "service account metadata") ---
	// The service account is a key runtime attribute for SCC selection
	// independent of namespace labels.
	ctx.ServiceAccount = pod.Spec.ServiceAccountName
	if ctx.ServiceAccount == "" {
		ctx.ServiceAccount = "default"
	}

	// --- Extract deployment phase (Section 2.1.3: "deployment phase") ---
	// Inferred from standard deployment labels or annotations.
	if pod.Labels != nil {
		if phase, ok := pod.Labels["deployment-phase"]; ok {
			ctx.DeploymentPhase = phase
		} else if track, ok := pod.Labels["track"]; ok {
			// Alternative label used by Istio/Flagger-style canary deploys
			ctx.DeploymentPhase = track
		}
	}
	if ctx.DeploymentPhase == "" && pod.Annotations != nil {
		if phase, ok := pod.Annotations["scc.poc/deployment-phase"]; ok {
			ctx.DeploymentPhase = phase
		}
	}
	if ctx.DeploymentPhase == "" {
		ctx.DeploymentPhase = "stable" // Default phase
	}

	// --- Extract telemetry signals (Section 2.1.3: "telemetry signals") ---
	// Telemetry signals are propagated via pod annotations by the cluster's
	// monitoring stack (e.g. Prometheus adapter, VPA recommendations).
	telemetryAnnotations := []string{
		"scc.poc/cpu-utilisation-tier",
		"scc.poc/memory-pressure",
		"scc.poc/request-rate-class",
		"scc.poc/error-rate",
		"scc.poc/risk-score",
	}
	if pod.Annotations != nil {
		for _, key := range telemetryAnnotations {
			if val, ok := pod.Annotations[key]; ok {
				ctx.TelemetrySignals[key] = val
			}
		}
	}

	return ctx
}

// ============================================================================
// Evaluate — Main Decision Logic
// ============================================================================

// Evaluate determines whether the given pod should have its SCC mutated.
// It extracts the full runtime context (Patent Section 2.1.3), consults
// the Governance API, and returns a Decision struct.
func (e *DecisionEngine) Evaluate(ctx context.Context, pod *corev1.Pod, namespace string) (*Decision, error) {
	logger := log.Log.WithName("decision-engine")

	// -----------------------------------------------------------------------
	// Step 1: Extract runtime context (Patent Section 2.1.3)
	// Extracts annotations, service account, deployment phase, telemetry signals.
	// -----------------------------------------------------------------------
	podCtx := ExtractPodContext(pod, namespace)

	logger.Info("Evaluating pod for SCC mutation",
		"pod", podCtx.PodName,
		"namespace", podCtx.Namespace,
		"currentSCC", podCtx.CurrentSCC,
		"serviceAccount", podCtx.ServiceAccount,
		"deploymentPhase", podCtx.DeploymentPhase,
		"telemetrySignals", podCtx.TelemetrySignals)

	// If the pod has no SCC annotation, we cannot make a decision
	if podCtx.CurrentSCC == "" {
		return &Decision{
			ShouldMutate: false,
			CurrentSCC:   "",
			Reason:       "Pod has no SCC annotation — skipping",
		}, nil
	}

	// -----------------------------------------------------------------------
	// Step 2: Ask the Governance API for an admission decision
	// Sends the full runtime context including service account and telemetry.
	// -----------------------------------------------------------------------
	checkReq := governance.AdmissionCheckRequest{
		PodName:          podCtx.PodName,
		Namespace:        podCtx.Namespace,
		CurrentSCC:       podCtx.CurrentSCC,
		Labels:           podCtx.Labels,
		ServiceAccount:   podCtx.ServiceAccount,
		DeploymentPhase:  podCtx.DeploymentPhase,
		TelemetrySignals: podCtx.TelemetrySignals,
	}

	checkResp, err := e.governanceClient.CheckAdmission(ctx, checkReq)
	if err != nil {
		// Fail-open: if the governance API is unreachable, allow the pod unchanged.
		// This prevents the webhook from blocking all pod creation if the API is down.
		logger.Error(err, "Governance API unreachable — fail-open, allowing pod unchanged")
		return &Decision{
			ShouldMutate: false,
			CurrentSCC:   podCtx.CurrentSCC,
			Reason:       fmt.Sprintf("Governance API error (fail-open): %v", err),
		}, nil
	}

	// -----------------------------------------------------------------------
	// Step 3: Process the governance response
	// -----------------------------------------------------------------------

	// If the governance API says don't mutate, allow unchanged
	if !checkResp.Allow || checkResp.MutateSCC == "" {
		return &Decision{
			ShouldMutate: false,
			CurrentSCC:   podCtx.CurrentSCC,
			Reason:       fmt.Sprintf("Governance decision: %s", checkResp.Reason),
		}, nil
	}

	// If the target SCC is the same as current, no mutation needed
	if checkResp.MutateSCC == podCtx.CurrentSCC {
		return &Decision{
			ShouldMutate: false,
			CurrentSCC:   podCtx.CurrentSCC,
			Reason:       "Target SCC is same as current — no mutation needed",
		}, nil
	}

	// -----------------------------------------------------------------------
	// Step 4: Decision — mutate the pod's SCC (and reconcile security context)
	// -----------------------------------------------------------------------
	logger.Info("Decision: MUTATE",
		"pod", podCtx.PodName,
		"fromSCC", podCtx.CurrentSCC,
		"toSCC", checkResp.MutateSCC,
		"reason", checkResp.Reason)

	return &Decision{
		ShouldMutate: true,
		CurrentSCC:   podCtx.CurrentSCC,
		TargetSCC:    checkResp.MutateSCC,
		Reason:       checkResp.Reason,
	}, nil
}

// ============================================================================
// Helper: Label Matching
// ============================================================================

// MatchesLabels checks whether a pod's labels match a set of required labels.
// All labels in 'required' must be present on the pod with matching values.
func MatchesLabels(podLabels, required map[string]string) bool {
	if len(required) == 0 {
		// Empty selector matches everything
		return true
	}

	for key, value := range required {
		if podLabels[key] != value {
			return false
		}
	}
	return true
}

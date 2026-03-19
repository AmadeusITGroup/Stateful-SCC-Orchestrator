// ============================================================================
// Package webhook — Admission Webhook Handler
//
// This file implements a Kubernetes Mutating Admission Webhook that intercepts
// Pod creation requests. The webhook:
//
//  1. Extracts the pod's current SCC annotation.
//  2. Checks with the Governance API whether the pod should be mutated.
//  3. If a migration is active, mutates the pod's SCC annotation to the
//     target SCC (e.g. "restricted" instead of "anyuid").
//  4. Returns an AdmissionResponse that either allows the pod as-is or
//     patches it with the new SCC.
//
// This enables zero-downtime SCC migration by transparently re-tagging pods
// as they are (re)created during rolling deployments.
// ============================================================================
package webhook

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	admissionv1 "k8s.io/api/admission/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/log"

	governance "github.com/scc-orchestration/scc-poc/pkg/governance"
)

// ============================================================================
// Constants
// ============================================================================

const (
	// sccAnnotationKey is the OpenShift annotation used to assign an SCC to a pod.
	sccAnnotationKey = "openshift.io/scc"

	// webhookPath is the URL path the webhook listens on.
	webhookPath = "/mutate-pods"

	// podMutationLogPath is the URL path for querying per-pod mutation records.
	podMutationLogPath = "/api/v1/pod-mutations"

	// podMutationLogMax is the maximum number of per-pod mutation records to retain.
	podMutationLogMax = 5000

	sccRestricted = "restricted"
	sccNonroot    = "nonroot"
	sccAnyuid     = "anyuid"
	sccPrivileged = "privileged"
)

// ============================================================================
// Per-Pod Mutation Log (Patent: "real-time, per-pod enforcement")
//
// The patent requires "per-pod real-time SCC policy enforcement." This log
// records every SCC mutation decision made by the webhook for each individual
// pod, including the pod's context attributes, the SCC transition, and the
// governance decision reason.
//
// In production, these records would be persisted to the SCCMigrationPlan CR
// status or emitted as Kubernetes Events. For this PoC, we maintain an
// in-memory ring buffer queryable via the /api/v1/pod-mutations endpoint.
// ============================================================================

// PodMutationEntry records a single per-pod SCC mutation decision.
type PodMutationEntry struct {
	Timestamp      string            `json:"timestamp"`
	PodName        string            `json:"podName"`
	Namespace      string            `json:"namespace"`
	FromSCC        string            `json:"fromSCC"`
	ToSCC          string            `json:"toSCC"`
	ServiceAccount string            `json:"serviceAccount"`
	DeployPhase    string            `json:"deploymentPhase"`
	Status         string            `json:"status"` // "Mutated", "Skipped", "Failed"
	Reason         string            `json:"reason"`
	Telemetry      map[string]string `json:"telemetrySignals,omitempty"`
}

// podMutationLog is an in-memory ring buffer holding per-pod mutation records.
var podMutationLog []PodMutationEntry

// recordPodMutation appends a per-pod mutation entry to the in-memory log.
func recordPodMutation(entry *PodMutationEntry) {
	podMutationLog = append(podMutationLog, *entry)
	// Ring buffer — trim oldest entries
	if len(podMutationLog) > podMutationLogMax {
		podMutationLog = podMutationLog[len(podMutationLog)-podMutationLogMax:]
	}
}

// ============================================================================
// AdmissionHandler
// ============================================================================

// AdmissionHandler handles incoming admission review requests.
type AdmissionHandler struct {
	// governanceClient communicates with the Governance API for policy checks.
	governanceClient *governance.Client

	// decisionEngine encapsulates the SCC mutation decision logic.
	decisionEngine *DecisionEngine
}

// NewAdmissionHandler creates a new webhook handler with the given governance client.
func NewAdmissionHandler(govClient *governance.Client) *AdmissionHandler {
	return &AdmissionHandler{
		governanceClient: govClient,
		decisionEngine:   NewDecisionEngine(govClient),
	}
}

// ============================================================================
// HTTP Handler — ServeHTTP
// ============================================================================

// ServeHTTP implements the http.Handler interface.
// It processes incoming AdmissionReview requests and returns AdmissionResponses.
func (h *AdmissionHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	logger := log.Log.WithName("webhook")

	// -----------------------------------------------------------------------
	// Step 1: Read and validate the request body
	// -----------------------------------------------------------------------
	body, err := io.ReadAll(r.Body)
	if err != nil {
		logger.Error(err, "Failed to read request body")
		http.Error(w, "failed to read body", http.StatusBadRequest)
		return
	}
	defer r.Body.Close()

	if len(body) == 0 {
		logger.Info("Empty request body")
		http.Error(w, "empty body", http.StatusBadRequest)
		return
	}

	// -----------------------------------------------------------------------
	// Step 2: Deserialise the AdmissionReview request
	// -----------------------------------------------------------------------
	admissionReview := &admissionv1.AdmissionReview{}
	if err := json.Unmarshal(body, admissionReview); err != nil {
		logger.Error(err, "Failed to unmarshal AdmissionReview")
		http.Error(w, "failed to unmarshal request", http.StatusBadRequest)
		return
	}

	// Ensure the request is present
	if admissionReview.Request == nil {
		logger.Info("AdmissionReview has no request")
		http.Error(w, "missing admission request", http.StatusBadRequest)
		return
	}

	logger.Info("Processing admission request",
		"uid", admissionReview.Request.UID,
		"namespace", admissionReview.Request.Namespace,
		"operation", admissionReview.Request.Operation)

	// -----------------------------------------------------------------------
	// Step 3: Process the admission request
	// -----------------------------------------------------------------------
	response := h.processAdmission(r.Context(), admissionReview.Request)

	// -----------------------------------------------------------------------
	// Step 4: Build and return the AdmissionReview response
	// -----------------------------------------------------------------------
	reviewResponse := &admissionv1.AdmissionReview{
		TypeMeta: metav1.TypeMeta{
			APIVersion: "admission.k8s.io/v1",
			Kind:       "AdmissionReview",
		},
		Response: response,
	}

	// Match the response UID to the request UID
	reviewResponse.Response.UID = admissionReview.Request.UID

	respBytes, err := json.Marshal(reviewResponse)
	if err != nil {
		logger.Error(err, "Failed to marshal AdmissionReview response")
		http.Error(w, "failed to marshal response", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(respBytes)

	logger.Info("Admission response sent",
		"uid", response.UID,
		"allowed", response.Allowed)
}

// ============================================================================
// Admission Processing
// ============================================================================

// processAdmission handles the core logic for a single admission request.
// It extracts the pod spec, evaluates governance rules, and optionally
// creates a JSON patch to mutate the SCC annotation.
func (h *AdmissionHandler) processAdmission(
	ctx context.Context,
	request *admissionv1.AdmissionRequest,
) *admissionv1.AdmissionResponse {
	logger := log.Log.WithName("webhook")

	// Only handle Pod creation/update
	if request.Resource.Resource != "pods" {
		logger.Info("Skipping non-pod resource", "resource", request.Resource.Resource)
		return allowResponse("not a pod resource")
	}

	// -----------------------------------------------------------------------
	// Deserialise the pod from the admission request
	// -----------------------------------------------------------------------
	pod := &corev1.Pod{}
	if err := json.Unmarshal(request.Object.Raw, pod); err != nil {
		logger.Error(err, "Failed to unmarshal pod object")
		return allowResponse("failed to unmarshal pod, allowing by default")
	}

	logger.Info("Evaluating pod",
		"pod", pod.Name,
		"namespace", request.Namespace,
		"annotations", pod.Annotations)

	// -----------------------------------------------------------------------
	// Evaluate the decision engine
	// -----------------------------------------------------------------------
	decision, err := h.decisionEngine.Evaluate(ctx, pod, request.Namespace)
	if err != nil {
		logger.Error(err, "Decision engine error — allowing pod by default")

		// Record per-pod mutation: failed evaluation
		podCtx := ExtractPodContext(pod, request.Namespace)
		recordPodMutation(&PodMutationEntry{
			Timestamp:      metav1.Now().Format("2006-01-02T15:04:05Z"),
			PodName:        podCtx.PodName,
			Namespace:      podCtx.Namespace,
			FromSCC:        podCtx.CurrentSCC,
			ToSCC:          "",
			ServiceAccount: podCtx.ServiceAccount,
			DeployPhase:    podCtx.DeploymentPhase,
			Status:         "Failed",
			Reason:         fmt.Sprintf("Decision engine error: %v", err),
			Telemetry:      podCtx.TelemetrySignals,
		})

		return allowResponse("decision engine error, fail-open")
	}

	// -----------------------------------------------------------------------
	// Extract full pod context for per-pod tracking (Patent: per-pod enforcement)
	// -----------------------------------------------------------------------
	podCtx := ExtractPodContext(pod, request.Namespace)

	// -----------------------------------------------------------------------
	// If no mutation needed, allow as-is and record the skip
	// -----------------------------------------------------------------------
	if !decision.ShouldMutate {
		// Record per-pod mutation: skipped
		recordPodMutation(&PodMutationEntry{
			Timestamp:      metav1.Now().Format("2006-01-02T15:04:05Z"),
			PodName:        podCtx.PodName,
			Namespace:      podCtx.Namespace,
			FromSCC:        podCtx.CurrentSCC,
			ToSCC:          "",
			ServiceAccount: podCtx.ServiceAccount,
			DeployPhase:    podCtx.DeploymentPhase,
			Status:         "Skipped",
			Reason:         decision.Reason,
			Telemetry:      podCtx.TelemetrySignals,
		})

		return allowResponse(decision.Reason)
	}

	// -----------------------------------------------------------------------
	// Build a JSON Patch to mutate the SCC annotation
	// -----------------------------------------------------------------------
	patch, err := buildSCCPatch(pod, decision.TargetSCC)
	if err != nil {
		logger.Error(err, "Failed to build SCC patch")

		// Record per-pod mutation: patch build failure
		recordPodMutation(&PodMutationEntry{
			Timestamp:      metav1.Now().Format("2006-01-02T15:04:05Z"),
			PodName:        podCtx.PodName,
			Namespace:      podCtx.Namespace,
			FromSCC:        decision.CurrentSCC,
			ToSCC:          decision.TargetSCC,
			ServiceAccount: podCtx.ServiceAccount,
			DeployPhase:    podCtx.DeploymentPhase,
			Status:         "Failed",
			Reason:         fmt.Sprintf("Patch build failed: %v", err),
			Telemetry:      podCtx.TelemetrySignals,
		})

		return allowResponse("patch build failed, allowing unmodified")
	}

	logger.Info("Mutating pod SCC",
		"pod", pod.Name,
		"fromSCC", decision.CurrentSCC,
		"toSCC", decision.TargetSCC)

	// -----------------------------------------------------------------------
	// Record per-pod mutation: successfully mutated (Patent: per-pod tracking)
	// -----------------------------------------------------------------------
	recordPodMutation(&PodMutationEntry{
		Timestamp:      metav1.Now().Format("2006-01-02T15:04:05Z"),
		PodName:        podCtx.PodName,
		Namespace:      podCtx.Namespace,
		FromSCC:        decision.CurrentSCC,
		ToSCC:          decision.TargetSCC,
		ServiceAccount: podCtx.ServiceAccount,
		DeployPhase:    podCtx.DeploymentPhase,
		Status:         "Mutated",
		Reason:         decision.Reason,
		Telemetry:      podCtx.TelemetrySignals,
	})

	return patchResponse(patch)
}

// ============================================================================
// Response Builders
// ============================================================================

// allowResponse creates an AdmissionResponse that allows the request unchanged.
func allowResponse(reason string) *admissionv1.AdmissionResponse {
	return &admissionv1.AdmissionResponse{
		Allowed: true,
		Result: &metav1.Status{
			Message: reason,
		},
	}
}

// patchResponse creates an AdmissionResponse that allows the request with
// a JSON patch applied.
func patchResponse(patch []byte) *admissionv1.AdmissionResponse {
	patchType := admissionv1.PatchTypeJSONPatch
	return &admissionv1.AdmissionResponse{
		Allowed:   true,
		Patch:     patch,
		PatchType: &patchType,
	}
}

// ============================================================================
// JSON Patch Builder
// ============================================================================

// patchOp represents a single JSON Patch operation (RFC 6902).
type patchOp struct {
	Op    string      `json:"op"`
	Path  string      `json:"path"`
	Value interface{} `json:"value,omitempty"`
}

// buildSCCPatch creates a JSON Patch that:
//  1. Sets (or adds) the SCC annotation on the pod to the target SCC.
//  2. Reconciles the pod's security context to align with the target SCC
//     (Pod Spec Reconciliation Agent — Patent Claim 5).
//
// The reconciliation agent patches:
//   - Disables privilege escalation on all containers.
//   - Drops unnecessary Linux capabilities (e.g. ALL).
//   - Adjusts SELinux options to match the target SCC profile.
//   - Sets runAsNonRoot for restricted/nonroot SCCs.
//   - Removes privileged mode for non-privileged SCCs.
func buildSCCPatch(pod *corev1.Pod, targetSCC string) ([]byte, error) {
	var patches []patchOp

	// -------------------------------------------------------------------
	// 1. Mutate the SCC annotation
	// -------------------------------------------------------------------
	if pod.Annotations == nil {
		// If annotations don't exist yet, add the entire map
		patches = append(patches, patchOp{
			Op:   "add",
			Path: "/metadata/annotations",
			Value: map[string]string{
				sccAnnotationKey: targetSCC,
			},
		})
	} else if _, exists := pod.Annotations[sccAnnotationKey]; exists {
		// Annotation exists — replace the value
		// NOTE: JSON pointer requires '~1' to escape '/' in annotation keys
		patches = append(patches, patchOp{
			Op:    "replace",
			Path:  fmt.Sprintf("/metadata/annotations/%s", escapeJSONPointer(sccAnnotationKey)),
			Value: targetSCC,
		})
	} else {
		// Annotations exist but this key is missing — add it
		patches = append(patches, patchOp{
			Op:    "add",
			Path:  fmt.Sprintf("/metadata/annotations/%s", escapeJSONPointer(sccAnnotationKey)),
			Value: targetSCC,
		})
	}

	// -------------------------------------------------------------------
	// 2. Pod Spec Reconciliation Agent (Patent Claim 5)
	//    Automatically patches pod security contexts during admission to
	//    align with the selected SCC policy requirements.
	// -------------------------------------------------------------------
	secPatches := buildSecurityContextPatches(pod, targetSCC)
	patches = append(patches, secPatches...)

	return json.Marshal(patches)
}

// buildSecurityContextPatches generates JSON Patch operations to reconcile the
// pod's security context with the target SCC requirements (Patent Claim 5).
//
// Per the patent: "patches pod security contexts during admission, including
// disabling privilege escalation, adjusting SELinux options, and dropping
// unnecessary Linux capabilities."
func buildSecurityContextPatches(pod *corev1.Pod, targetSCC string) []patchOp {
	var patches []patchOp

	// -------------------------------------------------------------------
	// 2a. Pod-level security context reconciliation
	// -------------------------------------------------------------------
	if pod.Spec.SecurityContext == nil {
		// Add pod-level securityContext if missing
		podSC := buildPodSecurityContext(targetSCC)
		patches = append(patches, patchOp{
			Op:    "add",
			Path:  "/spec/securityContext",
			Value: podSC,
		})
	} else {
		// Patch individual pod-level fields
		patches = append(patches, patchPodSecurityContext(pod.Spec.SecurityContext, targetSCC)...)
	}

	// -------------------------------------------------------------------
	// 2b. Container-level security context reconciliation
	//     Applies to all containers in the pod spec.
	// -------------------------------------------------------------------
	for i := range pod.Spec.Containers {
		basePath := fmt.Sprintf("/spec/containers/%d/securityContext", i)
		if pod.Spec.Containers[i].SecurityContext == nil {
			// Add container securityContext if missing
			csc := buildContainerSecurityContext(targetSCC)
			patches = append(patches, patchOp{
				Op:    "add",
				Path:  basePath,
				Value: csc,
			})
		} else {
			// Patch individual container-level fields
			patches = append(patches, patchContainerSecurityContext(pod.Spec.Containers[i].SecurityContext, basePath, targetSCC)...)
		}
	}

	// Apply the same reconciliation to init containers
	for i := range pod.Spec.InitContainers {
		basePath := fmt.Sprintf("/spec/initContainers/%d/securityContext", i)
		if pod.Spec.InitContainers[i].SecurityContext == nil {
			csc := buildContainerSecurityContext(targetSCC)
			patches = append(patches, patchOp{
				Op:    "add",
				Path:  basePath,
				Value: csc,
			})
		} else {
			patches = append(patches, patchContainerSecurityContext(pod.Spec.InitContainers[i].SecurityContext, basePath, targetSCC)...)
		}
	}

	return patches
}

// buildPodSecurityContext creates a pod-level SecurityContext aligned with the
// target SCC. Restricted and nonroot SCCs enforce runAsNonRoot; privileged
// SCCs allow any UID.
func buildPodSecurityContext(targetSCC string) map[string]interface{} {
	sc := map[string]interface{}{}

	switch targetSCC {
	case sccRestricted:
		// Restricted SCC — strictest enforcement
		sc["runAsNonRoot"] = true
		sc["seccompProfile"] = map[string]string{
			"type": "RuntimeDefault",
		}
		sc["seLinuxOptions"] = map[string]string{
			"level": "s0:c26,c5", // Example MCS label
		}
	case sccNonroot:
		// Nonroot SCC — must run as non-root user
		sc["runAsNonRoot"] = true
	case sccAnyuid:
		// AnyUID — no runAsNonRoot constraint, but disable privilege escalation
		// (empty — container-level patches handle the rest)
	case sccPrivileged:
		// Privileged — no pod-level restrictions
	default:
		// Unknown SCC — apply safe defaults
		sc["runAsNonRoot"] = true
	}

	return sc
}

// patchPodSecurityContext generates patches for an existing pod-level
// SecurityContext to align with the target SCC.
func patchPodSecurityContext(sc *corev1.PodSecurityContext, targetSCC string) []patchOp {
	var patches []patchOp

	switch targetSCC {
	case sccRestricted, sccNonroot:
		// Ensure runAsNonRoot is true
		if sc.RunAsNonRoot == nil || !*sc.RunAsNonRoot {
			patches = append(patches, patchOp{
				Op:    "add",
				Path:  "/spec/securityContext/runAsNonRoot",
				Value: true,
			})
		}
	}

	// For restricted SCC, add SELinux options if not already set
	if targetSCC == sccRestricted && sc.SELinuxOptions == nil {
		patches = append(patches, patchOp{
			Op:   "add",
			Path: "/spec/securityContext/seLinuxOptions",
			Value: map[string]string{
				"level": "s0:c26,c5",
			},
		})
	}

	return patches
}

// buildContainerSecurityContext creates a container-level SecurityContext
// aligned with the target SCC.
func buildContainerSecurityContext(targetSCC string) map[string]interface{} {
	sc := map[string]interface{}{}

	switch targetSCC {
	case sccRestricted:
		// Restricted — most hardened container security context
		sc["allowPrivilegeEscalation"] = false
		sc["privileged"] = false
		sc["readOnlyRootFilesystem"] = true
		sc["runAsNonRoot"] = true
		sc["capabilities"] = map[string]interface{}{
			"drop": []string{"ALL"},
		}
	case sccNonroot:
		// Nonroot — disable privilege escalation, drop caps
		sc["allowPrivilegeEscalation"] = false
		sc["privileged"] = false
		sc["runAsNonRoot"] = true
		sc["capabilities"] = map[string]interface{}{
			"drop": []string{"ALL"},
		}
	case sccAnyuid:
		// AnyUID — disable privilege escalation, drop caps, but allow any UID
		sc["allowPrivilegeEscalation"] = false
		sc["privileged"] = false
		sc["capabilities"] = map[string]interface{}{
			"drop": []string{"ALL"},
		}
	case sccPrivileged:
		// Privileged — allow everything (no restrictions)
		sc["allowPrivilegeEscalation"] = true
		sc["privileged"] = true
	default:
		// Unknown SCC — apply safe defaults
		sc["allowPrivilegeEscalation"] = false
		sc["capabilities"] = map[string]interface{}{
			"drop": []string{"ALL"},
		}
	}

	return sc
}

// patchContainerSecurityContext generates patches for an existing container-level
// SecurityContext to align with the target SCC.
func patchContainerSecurityContext(sc *corev1.SecurityContext, basePath, targetSCC string) []patchOp {
	var patches []patchOp

	switch targetSCC {
	case sccRestricted, sccNonroot, sccAnyuid:
		// Disable privilege escalation (Patent Claim 5: "disabling privilege escalation")
		if sc.AllowPrivilegeEscalation == nil || *sc.AllowPrivilegeEscalation {
			patches = append(patches, patchOp{
				Op:    "add",
				Path:  basePath + "/allowPrivilegeEscalation",
				Value: false,
			})
		}

		// Ensure container is not privileged
		if sc.Privileged != nil && *sc.Privileged {
			patches = append(patches, patchOp{
				Op:    "replace",
				Path:  basePath + "/privileged",
				Value: false,
			})
		}

		// Drop all capabilities (Patent Claim 5: "dropping unnecessary Linux capabilities")
		if sc.Capabilities == nil {
			patches = append(patches, patchOp{
				Op:   "add",
				Path: basePath + "/capabilities",
				Value: map[string]interface{}{
					"drop": []string{"ALL"},
				},
			})
		} else if len(sc.Capabilities.Drop) == 0 {
			patches = append(patches, patchOp{
				Op:    "add",
				Path:  basePath + "/capabilities/drop",
				Value: []string{"ALL"},
			})
		}

	case sccPrivileged:
		// Privileged SCC — ensure escalation and privileged mode are allowed
		if sc.AllowPrivilegeEscalation == nil || !*sc.AllowPrivilegeEscalation {
			patches = append(patches, patchOp{
				Op:    "add",
				Path:  basePath + "/allowPrivilegeEscalation",
				Value: true,
			})
		}
	}

	// For restricted SCC, add SELinux options at container level
	// (Patent Claim 5: "adjusting SELinux options")
	if targetSCC == sccRestricted && sc.SELinuxOptions == nil {
		patches = append(patches, patchOp{
			Op:   "add",
			Path: basePath + "/seLinuxOptions",
			Value: map[string]string{
				"level": "s0:c26,c5",
			},
		})
	}

	return patches
}

// escapeJSONPointer escapes special characters in JSON Pointer paths (RFC 6901).
// '~' → '~0', '/' → '~1'.
func escapeJSONPointer(s string) string {
	result := ""
	for _, c := range s {
		switch c {
		case '~':
			result += "~0"
		case '/':
			result += "~1"
		default:
			result += string(c)
		}
	}
	return result
}

// ============================================================================
// Path accessor (used by main.go to register the handler)
// ============================================================================

// Path returns the URL path the webhook listens on.
func Path() string {
	return webhookPath
}

// PodMutationLogPath returns the URL path for querying per-pod mutation records.
func PodMutationLogPath() string {
	return podMutationLogPath
}

// ============================================================================
// Per-Pod Mutation Log HTTP Handler
// ============================================================================

// PodMutationLogHandler serves the per-pod mutation log via HTTP.
// It returns the recent per-pod SCC mutation records as JSON.
//
// Supports query parameters:
//   - namespace: filter by namespace
//   - status:    filter by status (Mutated, Skipped, Failed)
//   - limit:     max entries to return (default 100)
//
// Example: GET /api/v1/pod-mutations?namespace=my-app&status=Mutated&limit=50
type PodMutationLogHandler struct{}

// ServeHTTP returns per-pod mutation records as JSON.
func (h *PodMutationLogHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	namespaceFilter := r.URL.Query().Get("namespace")
	statusFilter := r.URL.Query().Get("status")
	limitStr := r.URL.Query().Get("limit")

	limit := 100
	if limitStr != "" {
		if n, err := fmt.Sscanf(limitStr, "%d", &limit); err != nil || n != 1 {
			limit = 100
		}
	}

	// Filter entries
	filtered := make([]PodMutationEntry, 0, len(podMutationLog))
	for i := range podMutationLog {
		if namespaceFilter != "" && podMutationLog[i].Namespace != namespaceFilter {
			continue
		}
		if statusFilter != "" && podMutationLog[i].Status != statusFilter {
			continue
		}
		filtered = append(filtered, podMutationLog[i])
	}

	// Apply limit (return most recent)
	if len(filtered) > limit {
		filtered = filtered[len(filtered)-limit:]
	}

	// Build response with summary counts
	mutatedCount := 0
	skippedCount := 0
	failedCount := 0
	for i := range podMutationLog {
		switch podMutationLog[i].Status {
		case "Mutated":
			mutatedCount++
		case "Skipped":
			skippedCount++
		case "Failed":
			failedCount++
		}
	}

	response := map[string]interface{}{
		"total":   len(filtered),
		"entries": filtered,
		"summary": map[string]int{
			"totalRecords": len(podMutationLog),
			"mutated":      mutatedCount,
			"skipped":      skippedCount,
			"failed":       failedCount,
		},
	}

	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

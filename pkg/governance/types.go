// ============================================================================
// Package governance — Governance API Client Types
//
// Defines the request/response structures used to communicate with the
// external Governance API service. The Governance API is a Node.js service
// that evaluates organisational policies to approve or deny SCC migrations.
// ============================================================================
package governance

// ============================================================================
// Validation Request / Response
// ============================================================================

// ValidationRequest is sent to the Governance API to ask whether a migration
// plan is compliant with organisational policies.
type ValidationRequest struct {
	// PlanName is the name of the SCCMigrationPlan CR.
	PlanName string `json:"planName"`

	// Namespace is the namespace of the CR itself.
	Namespace string `json:"namespace"`

	// SourceSCC is the current SCC (e.g. "anyuid").
	SourceSCC string `json:"sourceSCC"`

	// TargetSCC is the desired SCC (e.g. "restricted").
	TargetSCC string `json:"targetSCC"`

	// Namespaces is the list of namespaces affected by the migration.
	Namespaces []string `json:"namespaces"`
}

// ValidationResponse is the response from the Governance API.
type ValidationResponse struct {
	// Approved is true if the migration plan passes all governance rules.
	Approved bool `json:"approved"`

	// Violations is a list of human-readable reasons the plan was rejected.
	// Empty when Approved is true.
	Violations []string `json:"violations,omitempty"`

	// RiskLevel indicates the assessed risk: "low", "medium", "high".
	RiskLevel string `json:"riskLevel,omitempty"`

	// Recommendations are optional suggestions for the operator.
	Recommendations []string `json:"recommendations,omitempty"`
}

// ============================================================================
// Admission Decision Request / Response
// ============================================================================

// AdmissionCheckRequest is sent to the Governance API by the webhook to
// determine whether a specific pod admission should be allowed/mutated.
// Includes full runtime context per patent Section 2.1.3.
type AdmissionCheckRequest struct {
	// PodName is the name of the pod being admitted.
	PodName string `json:"podName"`

	// Namespace is the namespace of the pod.
	Namespace string `json:"namespace"`

	// CurrentSCC is the SCC currently assigned to the pod.
	CurrentSCC string `json:"currentSCC"`

	// RequestedSCC is the SCC the pod is requesting (from annotations).
	RequestedSCC string `json:"requestedSCC,omitempty"`

	// Labels are the pod's labels for selector-based policy matching.
	Labels map[string]string `json:"labels,omitempty"`

	// ServiceAccount is the pod's service account name.
	// Used for fine-grained SCC enforcement independent of namespace labels (Claim 2).
	ServiceAccount string `json:"serviceAccount,omitempty"`

	// DeploymentPhase is the inferred deployment phase (e.g. "canary", "stable").
	// Extracted from pod labels/annotations (Section 2.1.3).
	DeploymentPhase string `json:"deploymentPhase,omitempty"`

	// TelemetrySignals are runtime telemetry hints extracted from pod annotations.
	// Used for risk-aware SCC version selection (Claim 2).
	TelemetrySignals map[string]string `json:"telemetrySignals,omitempty"`
}

// AdmissionCheckResponse is the Governance API's response for an admission check.
type AdmissionCheckResponse struct {
	// Allow is true if the pod should be admitted.
	Allow bool `json:"allow"`

	// MutateSCC if non-empty, the webhook should override the pod's SCC
	// to this value (used during migration phases).
	MutateSCC string `json:"mutateSCC,omitempty"`

	// Reason is a human-readable explanation of the decision.
	Reason string `json:"reason,omitempty"`
}

// ============================================================================
// Policy Rule (used for the Governance API's internal rule representation)
// ============================================================================

// PolicyRule represents a single governance policy rule as returned by
// the Governance API's /api/v1/policies endpoint.
type PolicyRule struct {
	// ID is the unique identifier for this rule.
	ID string `json:"id"`

	// Name is a human-readable name for the rule.
	Name string `json:"name"`

	// Description explains what the rule enforces.
	Description string `json:"description"`

	// Enabled indicates whether the rule is currently active.
	Enabled bool `json:"enabled"`

	// AllowedTransitions lists the SCC migrations this rule permits.
	// Format: "source→target" (e.g. "anyuid→restricted").
	AllowedTransitions []string `json:"allowedTransitions,omitempty"`

	// BlockedNamespaces lists namespaces where migrations are forbidden.
	BlockedNamespaces []string `json:"blockedNamespaces,omitempty"`
}

// ============================================================================
// Package v1 contains the API types for the SCC Orchestration PoC.
//
// The primary resource is SCCMigrationPlan, a custom Kubernetes resource that
// models the lifecycle of migrating workloads from one Security Context
// Constraint (SCC) to another in an OpenShift cluster.
// ============================================================================
package v1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ============================================================================
// Constants: Migration Phases
// ============================================================================

// MigrationPhase represents the current stage of an SCC migration lifecycle.
type MigrationPhase string

const (
	// PhasePending — the migration plan has been created but no action taken yet.
	PhasePending MigrationPhase = "Pending"

	// PhaseValidating — governance rules are being evaluated to ensure the
	// migration is allowed by organisational policy.
	PhaseValidating MigrationPhase = "Validating"

	// PhaseMirroring — Istio traffic mirroring is active; production traffic
	// is being shadowed to a v2 subset running under the target SCC so we can
	// observe behaviour without impacting live users.
	PhaseMirroring MigrationPhase = "Mirroring"

	// PhaseTrafficShifting — Incremental traffic shifting from old SCC pods
	// to new SCC pods is in progress (Patent Claim 6). Traffic percentage
	// gradually increases based on health signals.
	PhaseTrafficShifting MigrationPhase = "TrafficShifting"

	// PhaseMigrating — the controller is actively patching workloads to use
	// the target SCC. Pods are being rolled out with the new security context.
	PhaseMigrating MigrationPhase = "Migrating"

	// PhaseRollback — an error or governance violation triggered an automatic
	// rollback to the source SCC.
	PhaseRollback MigrationPhase = "Rollback"

	// PhaseCompleted — migration finished successfully; all targeted workloads
	// now run under the target SCC.
	PhaseCompleted MigrationPhase = "Completed"

	// PhaseFailed — migration could not be completed and manual intervention
	// is required.
	PhaseFailed MigrationPhase = "Failed"
)

// ============================================================================
// SCCMigrationPlan — Custom Resource Definition
// ============================================================================

// SCCMigrationPlanSpec defines the desired state of an SCC migration.
// The user fills this in when creating the CR.
type SCCMigrationPlanSpec struct {
	// SourceSCC is the name of the current SCC applied to the target workloads
	// (e.g. "anyuid", "privileged").
	SourceSCC string `json:"sourceSCC"`

	// TargetSCC is the name of the SCC we want to migrate workloads to
	// (e.g. "restricted", "nonroot").
	TargetSCC string `json:"targetSCC"`

	// Namespaces is the list of Kubernetes namespaces whose workloads should
	// be included in this migration plan.
	Namespaces []string `json:"namespaces"`

	// WorkloadSelectors lets the user optionally narrow the migration to
	// specific workloads within the selected namespaces (by label selector).
	// If empty, ALL workloads in the listed namespaces are targeted.
	WorkloadSelectors []WorkloadSelector `json:"workloadSelectors,omitempty"`

	// EnableTrafficMirroring controls whether the controller should set up
	// Istio VirtualService mirroring during the Mirroring phase.
	// Default: true.
	EnableTrafficMirroring bool `json:"enableTrafficMirroring"`

	// AutoRollbackOnFailure controls whether the controller should
	// automatically rollback if errors exceed the threshold.
	// Default: true.
	AutoRollbackOnFailure bool `json:"autoRollbackOnFailure"`

	// MaxFailurePercentage is the maximum percentage of pod failures allowed
	// during the Mirroring phase before triggering a rollback (0-100).
	MaxFailurePercentage int `json:"maxFailurePercentage,omitempty"`

	// GovernanceOverride allows skipping governance validation. Should only be
	// used in emergency scenarios. Requires elevated RBAC.
	GovernanceOverride bool `json:"governanceOverride,omitempty"`
}

// WorkloadSelector identifies a set of workloads by label matching.
type WorkloadSelector struct {
	// MatchLabels is a map of key-value pairs. A workload must match ALL labels
	// to be selected.
	MatchLabels map[string]string `json:"matchLabels"`
}

// SCCMigrationPlanStatus represents the observed/actual state of the migration
// as maintained by the controller during reconciliation.
type SCCMigrationPlanStatus struct {
	// Phase is the current lifecycle phase of the migration.
	Phase MigrationPhase `json:"phase"`

	// Message is a human-readable description of the current state.
	Message string `json:"message,omitempty"`

	// StartTime records when the controller first began processing this plan.
	StartTime *metav1.Time `json:"startTime,omitempty"`

	// CompletionTime records when the migration reached a terminal state.
	CompletionTime *metav1.Time `json:"completionTime,omitempty"`

	// MirrorStartTime records when traffic mirroring was activated.
	MirrorStartTime *metav1.Time `json:"mirrorStartTime,omitempty"`

	// TotalWorkloads is the count of workloads that match the selector criteria.
	TotalWorkloads int `json:"totalWorkloads"`

	// MigratedWorkloads is the count of workloads successfully migrated.
	MigratedWorkloads int `json:"migratedWorkloads"`

	// FailedWorkloads is the count of workloads that failed migration.
	FailedWorkloads int `json:"failedWorkloads"`

	// GovernanceApproved indicates whether the governance API approved this plan.
	GovernanceApproved bool `json:"governanceApproved"`

	// GovernanceViolations lists any governance rule violations detected.
	GovernanceViolations []string `json:"governanceViolations,omitempty"`

	// RiskScore is the ML-predicted risk score (0.0–1.0) calculated during
	// the Validating phase (Patent Claim 3).
	RiskScore float64 `json:"riskScore,omitempty"`

	// RiskLevel is the categorised risk level ("Low", "Medium", "High", "Critical").
	RiskLevel string `json:"riskLevel,omitempty"`

	// TrafficShiftPercentage tracks the current percentage of live traffic
	// being routed to the new SCC pods during incremental shifting (Claim 6).
	TrafficShiftPercentage int `json:"trafficShiftPercentage,omitempty"`

	// ActiveSCCVersions tracks the concurrent SCC policy versions currently
	// active in the cluster for this migration (dual-layer abstraction, Claim 1.1).
	ActiveSCCVersions []string `json:"activeSCCVersions,omitempty"`

	// SCCVersionHistory is the full versioned history of SCC policy activations
	// and deactivations during this migration (Patent Claim 1.1).
	// Enables operators to audit which SCC versions were active at any time.
	SCCVersionHistory []SCCVersionRecord `json:"sccVersionHistory,omitempty"`

	// PodMigrationResults holds per-pod SCC migration records created by the
	// admission webhook. This provides granular, per-pod observability into
	// which pods had their SCC mutated (Patent: "per-pod enforcement").
	PodMigrationResults []PodMigrationRecord `json:"podMigrationResults,omitempty"`

	// Conditions provides detailed, machine-readable status conditions
	// following the standard Kubernetes conditions pattern.
	Conditions []metav1.Condition `json:"conditions,omitempty"`

	// WorkloadResults holds per-workload migration results for observability.
	WorkloadResults []WorkloadResult `json:"workloadResults,omitempty"`
}

// WorkloadResult captures the migration outcome for a single workload.
type WorkloadResult struct {
	// Name is the workload name (e.g. "deployment/my-app").
	Name string `json:"name"`

	// Namespace is the workload's namespace.
	Namespace string `json:"namespace"`

	// Status is "Success", "Failed", or "Pending".
	Status string `json:"status"`

	// Message contains additional detail on success or failure reason.
	Message string `json:"message,omitempty"`

	// MigratedAt records when this individual workload was migrated.
	MigratedAt *metav1.Time `json:"migratedAt,omitempty"`
}

// ============================================================================
// SCC Version Registry (Patent Claim 1.1 — Dual-Layer SCC Abstraction)
//
// "A dual-layer SCC abstraction module maintaining concurrent SCC policy
// versions." The system records every SCC version that is activated or
// deactivated during a migration so operators can audit which SCC policies
// were active at any point in time.
// ============================================================================

// SCCVersionRecord captures the lifecycle of a single SCC policy version
// within a migration. This enables historical tracking of which SCC versions
// were active, when they were activated/deactivated, and their final status.
type SCCVersionRecord struct {
	// Version is the SCC policy name (e.g. "restricted", "anyuid").
	Version string `json:"version"`

	// Role indicates whether this version is the "source" (being migrated from)
	// or "target" (being migrated to) in the current migration.
	Role string `json:"role"` // "source" or "target"

	// ActivatedAt records when this SCC version became active in the cluster
	// for this migration plan.
	ActivatedAt *metav1.Time `json:"activatedAt,omitempty"`

	// DeactivatedAt records when this SCC version was retired. A nil value
	// means the version is still active.
	DeactivatedAt *metav1.Time `json:"deactivatedAt,omitempty"`

	// Status is the current lifecycle state: "Active", "Deprecated", "Retired".
	Status string `json:"status"`

	// PodCount is the number of pods currently running under this SCC version.
	// Updated during reconciliation.
	PodCount int `json:"podCount"`
}

// ============================================================================
// Per-Pod Migration Record (Patent: "real-time, per-pod enforcement")
//
// The patent requires "per-pod real-time SCC policy enforcement." This type
// records the SCC mutation outcome for each individual pod, providing
// granular observability into which pods had their SCC changed, when, and
// the result.
// ============================================================================

// PodMigrationRecord captures the SCC migration outcome for a single pod.
// Each entry is created by the admission webhook when it mutates a pod's SCC.
type PodMigrationRecord struct {
	// PodName is the name of the pod that was mutated.
	PodName string `json:"podName"`

	// Namespace is the pod's namespace.
	Namespace string `json:"namespace"`

	// FromSCC is the SCC the pod was running under before mutation.
	FromSCC string `json:"fromSCC"`

	// ToSCC is the SCC the pod was mutated to.
	ToSCC string `json:"toSCC"`

	// ServiceAccount is the pod's service account (context attribute, Claim 2).
	ServiceAccount string `json:"serviceAccount,omitempty"`

	// MutatedAt records when the mutation occurred.
	MutatedAt *metav1.Time `json:"mutatedAt,omitempty"`

	// Status is "Mutated", "Skipped", or "Failed".
	Status string `json:"status"`

	// Reason provides a human-readable explanation of the mutation decision.
	Reason string `json:"reason,omitempty"`
}

// ============================================================================
// Top-Level Resource Types (used by controller-runtime)
// ============================================================================

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="Source",type=string,JSONPath=`.spec.sourceSCC`
// +kubebuilder:printcolumn:name="Target",type=string,JSONPath=`.spec.targetSCC`
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=`.status.phase`
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=`.metadata.creationTimestamp`

// SCCMigrationPlan is the Schema for the sccmigrationplans API.
// It represents a declarative plan to migrate workloads from one SCC to another.
type SCCMigrationPlan struct {
	metav1.TypeMeta   `json:",inline"`
	metav1.ObjectMeta `json:"metadata,omitempty"`

	Spec   SCCMigrationPlanSpec   `json:"spec,omitempty"`
	Status SCCMigrationPlanStatus `json:"status,omitempty"`
}

// +kubebuilder:object:root=true

// SCCMigrationPlanList contains a list of SCCMigrationPlan resources.
type SCCMigrationPlanList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitempty"`

	Items []SCCMigrationPlan `json:"items"`
}

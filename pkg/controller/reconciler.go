// ============================================================================
// Package controller — SCCMigrationPlan Reconciler
//
// This is the heart of the SCC Orchestration system. The reconciler watches
// SCCMigrationPlan custom resources and drives them through their lifecycle
// phases: Pending → Validating → Mirroring → Migrating → Completed.
//
// On each reconciliation loop the controller:
//  1. Reads the current state of the SCCMigrationPlan CR.
//  2. Determines the next action based on the current phase.
//  3. Calls the governance API for validation (if in Validating phase).
//  4. Manages Istio VirtualService mirroring (if in Mirroring phase).
//  5. Patches workload security contexts (if in Migrating phase).
//  6. Updates the CR status with progress and conditions.
//
// The reconciler follows the controller-runtime Reconciler interface pattern.
// ============================================================================
package controller

import (
	"context"
	"fmt"
	"time"

	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/reconcile"

	v1 "github.com/scc-orchestration/scc-poc/pkg/api/v1"
	governance "github.com/scc-orchestration/scc-poc/pkg/governance"
)

const workloadStatusSuccess = "Success"

// ============================================================================
// Reconciler struct
// ============================================================================

// SCCMigrationPlanReconciler reconciles SCCMigrationPlan objects.
// It embeds the controller-runtime client and scheme for Kubernetes API access.
type SCCMigrationPlanReconciler struct {
	// client is the controller-runtime client for reading/writing K8s resources.
	client.Client

	// Scheme holds the API type registrations for serialisation.
	Scheme *runtime.Scheme

	// GovernanceClient communicates with the external Governance API.
	GovernanceClient *governance.Client

	// RiskEngine provides ML-based risk analytics for migration plans (Claim 3).
	RiskEngine *RiskEngine

	// RequeueInterval is how long to wait before re-checking a non-terminal plan.
	RequeueInterval time.Duration
}

// ============================================================================
// Reconcile — main reconciliation loop
// ============================================================================

// Reconcile is called by the controller-runtime framework whenever an
// SCCMigrationPlan resource is created, updated, or deleted.
//
// It returns a ctrl.Result that tells the framework whether and when to
// requeue this resource for another reconciliation pass.
func (r *SCCMigrationPlanReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	logger := log.FromContext(ctx).WithValues("migrationplan", req.NamespacedName)
	logger.Info("Reconciling SCCMigrationPlan")

	// -----------------------------------------------------------------------
	// Step 1: Fetch the SCCMigrationPlan CR
	// -----------------------------------------------------------------------
	plan := &v1.SCCMigrationPlan{}
	if err := r.Get(ctx, req.NamespacedName, plan); err != nil {
		if errors.IsNotFound(err) {
			// CR was deleted — nothing to do
			logger.Info("SCCMigrationPlan not found, likely deleted")
			return ctrl.Result{}, nil
		}
		logger.Error(err, "Failed to fetch SCCMigrationPlan")
		return ctrl.Result{}, err
	}

	// -----------------------------------------------------------------------
	// Step 2: Skip if already in a terminal phase
	// -----------------------------------------------------------------------
	if IsTerminalPhase(plan.Status.Phase) {
		logger.Info("Plan is in terminal phase, no action needed", "phase", plan.Status.Phase)
		return ctrl.Result{}, nil
	}

	// -----------------------------------------------------------------------
	// Step 3: Route to the handler for the current phase
	// -----------------------------------------------------------------------
	var result ctrl.Result
	var err error

	switch plan.Status.Phase {
	case "", v1.PhasePending:
		result, err = r.handlePending(ctx, plan)
	case v1.PhaseValidating:
		result, err = r.handleValidating(ctx, plan)
	case v1.PhaseMirroring:
		result, err = r.handleMirroring(ctx, plan)
	case v1.PhaseTrafficShifting:
		result, err = r.handleTrafficShifting(ctx, plan)
	case v1.PhaseMigrating:
		result, err = r.handleMigrating(ctx, plan)
	case v1.PhaseRollback:
		result, err = r.handleRollback(ctx, plan)
	default:
		logger.Info("Unknown phase", "phase", plan.Status.Phase)
		return ctrl.Result{}, nil
	}

	if err != nil {
		logger.Error(err, "Error during reconciliation", "phase", plan.Status.Phase)
	}

	return result, err
}

// ============================================================================
// Phase Handlers
// ============================================================================

// handlePending processes a newly created migration plan.
// It initialises the status, records the start time, and transitions to Validating.
func (r *SCCMigrationPlanReconciler) handlePending(ctx context.Context, plan *v1.SCCMigrationPlan) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	logger.Info("Handling Pending phase — initialising migration plan")

	// Validate basic spec requirements
	if plan.Spec.SourceSCC == "" || plan.Spec.TargetSCC == "" {
		return r.transitionTo(ctx, plan, v1.PhaseFailed,
			"Invalid spec: sourceSCC and targetSCC are required")
	}
	if len(plan.Spec.Namespaces) == 0 {
		return r.transitionTo(ctx, plan, v1.PhaseFailed,
			"Invalid spec: at least one namespace is required")
	}

	// Initialise status fields
	now := metav1.Now()
	plan.Status.StartTime = &now
	plan.Status.TotalWorkloads = 0
	plan.Status.MigratedWorkloads = 0
	plan.Status.FailedWorkloads = 0

	// Transition to Validating
	return r.transitionTo(ctx, plan, v1.PhaseValidating,
		"Spec validated, proceeding to governance validation")
}

// handleValidating calls the Governance API to check whether this migration
// plan complies with organisational policies.
func (r *SCCMigrationPlanReconciler) handleValidating(ctx context.Context, plan *v1.SCCMigrationPlan) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	logger.Info("Handling Validating phase — checking governance rules")

	// Skip governance check if override is set
	if plan.Spec.GovernanceOverride {
		logger.Info("Governance override enabled — skipping validation")
		plan.Status.GovernanceApproved = true
		return r.advanceAfterValidation(ctx, plan)
	}

	// Build governance validation request
	govReq := &governance.ValidationRequest{
		PlanName:   plan.Name,
		Namespace:  plan.Namespace,
		SourceSCC:  plan.Spec.SourceSCC,
		TargetSCC:  plan.Spec.TargetSCC,
		Namespaces: plan.Spec.Namespaces,
	}

	// Call the Governance API
	govResp, err := r.GovernanceClient.ValidateMigration(ctx, govReq)
	if err != nil {
		logger.Error(err, "Failed to call Governance API")
		// Requeue — the governance API may be temporarily unavailable
		return ctrl.Result{RequeueAfter: 30 * time.Second}, nil
	}

	// Check governance response
	if !govResp.Approved {
		plan.Status.GovernanceApproved = false
		plan.Status.GovernanceViolations = govResp.Violations
		return r.transitionTo(ctx, plan, v1.PhaseFailed,
			fmt.Sprintf("Governance validation failed: %v", govResp.Violations))
	}

	// Governance approved
	plan.Status.GovernanceApproved = true
	plan.Status.GovernanceViolations = nil
	logger.Info("Governance validation passed")

	// -----------------------------------------------------------------------
	// ML-Based Risk Assessment (Patent Claim 3)
	// "The stateful migration orchestrator uses machine learning models trained
	// on cluster telemetry data to predict migration risk levels and dynamically
	// adjust rollout sequences."
	// -----------------------------------------------------------------------
	if r.RiskEngine != nil {
		assessment := r.RiskEngine.Assess(plan)
		logger.Info("Risk assessment completed",
			"riskScore", fmt.Sprintf("%.2f", assessment.Score),
			"riskLevel", assessment.Level,
			"recommendedBatchSize", assessment.RecommendedBatchSize,
			"recommendedDelay", assessment.RecommendedDelay,
			"summary", assessment.Summary)

		// Record risk assessment in status for observability
		plan.Status.RiskScore = assessment.Score
		plan.Status.RiskLevel = string(assessment.Level)

		// Block critical-risk migrations unless governance override is set
		if assessment.Level == RiskCritical && !plan.Spec.GovernanceOverride {
			return r.transitionTo(ctx, plan, v1.PhaseFailed,
				fmt.Sprintf("Risk assessment too high (%.0f%% — %s): %s",
					assessment.Score*100, assessment.Level, assessment.Summary))
		}
	}

	return r.advanceAfterValidation(ctx, plan)
}

// advanceAfterValidation decides the next phase after governance approval:
// Mirroring (if enabled) → TrafficShifting → Migrating.
// Also initialises the dual-layer SCC version tracking (Claim 1.1).
func (r *SCCMigrationPlanReconciler) advanceAfterValidation(ctx context.Context, plan *v1.SCCMigrationPlan) (ctrl.Result, error) {
	// -----------------------------------------------------------------------
	// Dual-Layer SCC Abstraction (Patent Claim 1.1)
	// "A dual-layer SCC abstraction layer configured to maintain concurrent
	// versions of SCC policies."
	// Record both SCC versions as concurrently active.
	// -----------------------------------------------------------------------
	plan.Status.ActiveSCCVersions = []string{plan.Spec.SourceSCC, plan.Spec.TargetSCC}

	// -----------------------------------------------------------------------
	// SCC Version History Recording (Patent Claim 1.1)
	// Record the activation of both SCC versions in the version history.
	// This provides an auditable timeline of when SCC versions were activated
	// and deactivated during the migration lifecycle.
	// -----------------------------------------------------------------------
	now := metav1.Now()
	plan.Status.SCCVersionHistory = []v1.SCCVersionRecord{
		{
			Version:     plan.Spec.SourceSCC,
			Role:        "source",
			ActivatedAt: &now,
			Status:      "Active",
			PodCount:    0, // Updated during Migrating phase
		},
		{
			Version:     plan.Spec.TargetSCC,
			Role:        "target",
			ActivatedAt: &now,
			Status:      "Active",
			PodCount:    0, // Updated as pods are mutated
		},
	}

	if PhaseRequiresMirroring(&plan.Spec) {
		return r.transitionTo(ctx, plan, v1.PhaseMirroring,
			"Governance approved, enabling traffic mirroring")
	}
	return r.transitionTo(ctx, plan, v1.PhaseMigrating,
		"Governance approved, mirroring disabled — starting direct migration")
}

// handleMirroring manages the traffic mirroring phase.
// It configures Istio VirtualService mirroring to shadow traffic to the v2
// subset (running with the target SCC) and monitors for errors.
func (r *SCCMigrationPlanReconciler) handleMirroring(ctx context.Context, plan *v1.SCCMigrationPlan) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	logger.Info("Handling Mirroring phase — managing traffic mirroring")

	// Record the mirroring start time on the first pass
	if plan.Status.MirrorStartTime == nil {
		now := metav1.Now()
		plan.Status.MirrorStartTime = &now

		// ----------------------------------------------------------------
		// NOTE: In a production system, this is where we would:
		//   1. Create/update an Istio VirtualService with mirror config.
		//   2. Create/update an Istio DestinationRule with v2 subset.
		//
		// For this PoC we simulate by updating status and requeueing.
		// ----------------------------------------------------------------
		logger.Info("Istio traffic mirroring activated",
			"sourceSCC", plan.Spec.SourceSCC,
			"targetSCC", plan.Spec.TargetSCC)

		if err := r.Status().Update(ctx, plan); err != nil {
			return ctrl.Result{}, err
		}

		// Requeue to check mirroring results after an observation window
		return ctrl.Result{RequeueAfter: r.RequeueInterval}, nil
	}

	// -----------------------------------------------------------------------
	// Evaluate mirroring results (simulated for PoC)
	// In production, we would query Prometheus/Istio metrics here.
	// -----------------------------------------------------------------------
	logger.Info("Evaluating mirroring results",
		"failed", plan.Status.FailedWorkloads,
		"total", plan.Status.TotalWorkloads)

	// Check if we should auto-rollback based on failure threshold
	if ShouldAutoRollback(&plan.Spec, &plan.Status) {
		return r.transitionTo(ctx, plan, v1.PhaseRollback,
			fmt.Sprintf("Failure threshold exceeded during mirroring (%d/%d)",
				plan.Status.FailedWorkloads, plan.Status.TotalWorkloads))
	}

	// Mirroring looks healthy — advance to TrafficShifting (Claim 6)
	return r.transitionTo(ctx, plan, v1.PhaseTrafficShifting,
		"Mirroring phase completed successfully, starting incremental traffic shifting")
}

// handleTrafficShifting implements incremental traffic shifting from old SCC
// pods to new SCC pods (Patent Claim 6).
//
// Per the patent: "Gradually shifts incremental traffic from old SCC pods to
// new SCC pods based on health signals. In the event of failure or SLA impact,
// the controller triggers rollback."
//
// The shifting progresses: 10% → 25% → 50% → 75% → 100%, checking health
// at each step. Only when 100% is reached does it advance to Migrating.
func (r *SCCMigrationPlanReconciler) handleTrafficShifting(ctx context.Context, plan *v1.SCCMigrationPlan) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	logger.Info("Handling TrafficShifting phase — incremental traffic shifting")

	// -----------------------------------------------------------------------
	// Readiness Gating (Patent Claim 6, Section 2.4.1)
	// "The controller gates deployment rollout using readiness probes and
	// health checks."
	//
	// Before advancing the traffic percentage, verify that the new SCC pods
	// are healthy by checking readiness.
	// -----------------------------------------------------------------------
	if !r.checkReadinessGate(ctx, plan) {
		logger.Info("Readiness gate not passed — waiting for new SCC pods to become healthy")
		return ctrl.Result{RequeueAfter: r.RequeueInterval}, nil
	}

	// -----------------------------------------------------------------------
	// Incremental Traffic Shifting Steps
	// -----------------------------------------------------------------------
	shiftSteps := []int{10, 25, 50, 75, 100}
	currentPct := plan.Status.TrafficShiftPercentage

	// Find the next step
	nextPct := 100
	for _, step := range shiftSteps {
		if step > currentPct {
			nextPct = step
			break
		}
	}

	logger.Info("Shifting traffic",
		"from", fmt.Sprintf("%d%%", currentPct),
		"to", fmt.Sprintf("%d%%", nextPct))

	// -----------------------------------------------------------------------
	// NOTE: In production, this would update the Istio VirtualService weights:
	//   - v1 (source SCC): weight = 100 - nextPct
	//   - v2 (target SCC): weight = nextPct
	// For this PoC, we simulate by updating the status.
	// -----------------------------------------------------------------------
	plan.Status.TrafficShiftPercentage = nextPct

	// Check for health degradation (simulated — in production query Prometheus)
	if ShouldAutoRollback(&plan.Spec, &plan.Status) {
		return r.transitionTo(ctx, plan, v1.PhaseRollback,
			fmt.Sprintf("Health degradation detected at %d%% traffic shift — rolling back", nextPct))
	}

	// If we've reached 100%, advance to Migrating
	if nextPct >= 100 {
		return r.transitionTo(ctx, plan, v1.PhaseMigrating,
			"Traffic fully shifted to new SCC pods — starting workload migration")
	}

	// Persist the updated shift percentage
	if err := r.Status().Update(ctx, plan); err != nil {
		return ctrl.Result{}, err
	}

	// Requeue to progress to the next shift step
	return ctrl.Result{RequeueAfter: r.RequeueInterval}, nil
}

// checkReadinessGate verifies that new SCC pods are healthy and ready before
// allowing traffic to be shifted to them (Patent Claim 6, Section 2.4.1).
//
// Per the patent: "gates deployment rollout using readiness probes and health
// checks."
//
// In production, this would:
//  1. List pods in the target namespaces with the v2 (new SCC) label.
//  2. Check that all pods have Ready=True condition.
//  3. Optionally query Prometheus for error rate / latency SLA checks.
//
// For this PoC, we simulate readiness as always passing.
func (r *SCCMigrationPlanReconciler) checkReadinessGate(ctx context.Context, plan *v1.SCCMigrationPlan) bool {
	logger := log.FromContext(ctx)

	// -----------------------------------------------------------------------
	// NOTE: Production implementation would:
	//
	//   podList := &corev1.PodList{}
	//   r.List(ctx, podList,
	//       client.InNamespace(ns),
	//       client.MatchingLabels{"scc-version": "v2"})
	//
	//   for _, pod := range podList.Items {
	//       for _, cond := range pod.Status.Conditions {
	//           if cond.Type == corev1.PodReady && cond.Status != corev1.ConditionTrue {
	//               return false
	//           }
	//       }
	//   }
	// -----------------------------------------------------------------------

	logger.Info("Readiness gate check passed (simulated)",
		"namespaces", plan.Spec.Namespaces)
	return true
}

// handleMigrating performs the actual SCC migration on target workloads.
// It iterates over the selected namespaces and workloads, patches their
// security contexts, and tracks per-workload results.
func (r *SCCMigrationPlanReconciler) handleMigrating(ctx context.Context, plan *v1.SCCMigrationPlan) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	logger.Info("Handling Migrating phase — patching workloads")

	// -----------------------------------------------------------------------
	// NOTE: In production, this phase would:
	//   1. List Deployments/StatefulSets in the target namespaces.
	//   2. Filter by WorkloadSelectors if specified.
	//   3. Patch the pod template's securityContext / SCC annotation.
	//   4. Wait for rollout to complete.
	//   5. Record success/failure per workload.
	//
	// For this PoC we simulate the migration of workloads.
	// -----------------------------------------------------------------------

	// Simulate discovering workloads
	if plan.Status.TotalWorkloads == 0 {
		// Simulate finding workloads in the target namespaces
		plan.Status.TotalWorkloads = len(plan.Spec.Namespaces) * 3 // assume 3 per namespace
		plan.Status.WorkloadResults = r.simulateWorkloadDiscovery(plan)
		logger.Info("Discovered workloads", "count", plan.Status.TotalWorkloads)
	}

	// Simulate migrating each workload
	migratedCount := 0
	failedCount := 0
	now := metav1.Now()

	for i := range plan.Status.WorkloadResults {
		wr := &plan.Status.WorkloadResults[i]
		if wr.Status == "Pending" {
			// Simulate successful migration (in production: patch + wait for rollout)
			wr.Status = workloadStatusSuccess
			wr.Message = fmt.Sprintf("Migrated from %s to %s", plan.Spec.SourceSCC, plan.Spec.TargetSCC)
			wr.MigratedAt = &now
		}
		// Count final tallies (after all status updates have been applied)
		switch wr.Status {
		case workloadStatusSuccess:
			migratedCount++
		case "Failed":
			failedCount++
		}
	}

	plan.Status.MigratedWorkloads = migratedCount
	plan.Status.FailedWorkloads = failedCount

	// Check for rollback condition
	if ShouldAutoRollback(&plan.Spec, &plan.Status) {
		return r.transitionTo(ctx, plan, v1.PhaseRollback,
			fmt.Sprintf("Migration failure threshold exceeded (%d/%d failed)",
				failedCount, plan.Status.TotalWorkloads))
	}

	// All workloads processed — complete the migration
	completionTime := metav1.Now()
	plan.Status.CompletionTime = &completionTime

	// -----------------------------------------------------------------------
	// SCC Version History: Deactivate source, finalise target (Claim 1.1)
	// Record that the source SCC is now retired and the target SCC is the
	// sole active version. Update pod counts for auditing.
	// -----------------------------------------------------------------------
	for i := range plan.Status.SCCVersionHistory {
		vr := &plan.Status.SCCVersionHistory[i]
		if vr.Role == "source" {
			vr.Status = "Retired"
			vr.DeactivatedAt = &completionTime
			vr.PodCount = 0
		} else if vr.Role == "target" {
			vr.Status = "Active"
			vr.PodCount = migratedCount
		}
	}
	// After completion, only the target SCC is active
	plan.Status.ActiveSCCVersions = []string{plan.Spec.TargetSCC}

	return r.transitionTo(ctx, plan, v1.PhaseCompleted,
		fmt.Sprintf("Migration completed: %d/%d workloads migrated successfully",
			migratedCount, plan.Status.TotalWorkloads))
}

// handleRollback reverts workloads back to the source SCC.
func (r *SCCMigrationPlanReconciler) handleRollback(ctx context.Context, plan *v1.SCCMigrationPlan) (ctrl.Result, error) {
	logger := log.FromContext(ctx)
	logger.Info("Handling Rollback phase — reverting workloads to source SCC")

	// -----------------------------------------------------------------------
	// NOTE: In production, this phase would:
	//   1. Re-patch all migrated workloads back to the source SCC.
	//   2. Remove Istio mirroring configuration.
	//   3. Wait for all rollouts to complete.
	//   4. Verify pods are healthy under the original SCC.
	// -----------------------------------------------------------------------

	// Mark all "Success" workloads as rolled back
	for i := range plan.Status.WorkloadResults {
		wr := &plan.Status.WorkloadResults[i]
		if wr.Status == workloadStatusSuccess {
			wr.Status = "RolledBack"
			wr.Message = fmt.Sprintf("Rolled back to %s", plan.Spec.SourceSCC)
		}
	}

	completionTime := metav1.Now()
	plan.Status.CompletionTime = &completionTime

	// -----------------------------------------------------------------------
	// SCC Version History: Deactivate target, restore source (Claim 1.1)
	// On rollback, the target SCC is retired and the source is the sole
	// active version again. This provides an audit trail of the failed attempt.
	// -----------------------------------------------------------------------
	for i := range plan.Status.SCCVersionHistory {
		vr := &plan.Status.SCCVersionHistory[i]
		if vr.Role == "target" {
			vr.Status = "Retired"
			vr.DeactivatedAt = &completionTime
			vr.PodCount = 0
		} else if vr.Role == "source" {
			vr.Status = "Active"
		}
	}
	// Restore only the source SCC as active
	plan.Status.ActiveSCCVersions = []string{plan.Spec.SourceSCC}

	return r.transitionTo(ctx, plan, v1.PhaseFailed,
		"Rollback completed — migration plan requires manual review")
}

// ============================================================================
// Helper Methods
// ============================================================================

// transitionTo updates the plan's phase and status message, validates the
// transition, and persists the change.
func (r *SCCMigrationPlanReconciler) transitionTo(
	ctx context.Context,
	plan *v1.SCCMigrationPlan,
	newPhase v1.MigrationPhase,
	message string,
) (ctrl.Result, error) {
	logger := log.FromContext(ctx)

	currentPhase := plan.Status.Phase
	if currentPhase == "" {
		currentPhase = v1.PhasePending
	}

	// Validate the transition
	if !IsValidTransition(currentPhase, newPhase) {
		logger.Error(nil, "Invalid phase transition",
			"from", currentPhase, "to", newPhase)
		return ctrl.Result{}, fmt.Errorf("invalid transition from %s to %s", currentPhase, newPhase)
	}

	logger.Info("Phase transition",
		"from", currentPhase,
		"to", newPhase,
		"message", message)

	// Update the status
	plan.Status.Phase = newPhase
	plan.Status.Message = message

	// Add a condition for auditability
	condition := metav1.Condition{
		Type:               string(newPhase),
		Status:             metav1.ConditionTrue,
		LastTransitionTime: metav1.Now(),
		Reason:             "PhaseTransition",
		Message:            message,
	}
	plan.Status.Conditions = append(plan.Status.Conditions, condition)

	// Persist the status update
	if err := r.Status().Update(ctx, plan); err != nil {
		logger.Error(err, "Failed to update SCCMigrationPlan status")
		return ctrl.Result{}, err
	}

	// If not terminal, requeue for the next phase
	if !IsTerminalPhase(newPhase) {
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}

	return ctrl.Result{}, nil
}

// simulateWorkloadDiscovery creates placeholder WorkloadResult entries
// to simulate discovering real workloads in the target namespaces.
func (r *SCCMigrationPlanReconciler) simulateWorkloadDiscovery(plan *v1.SCCMigrationPlan) []v1.WorkloadResult {
	var results []v1.WorkloadResult

	// For each namespace, simulate 3 workloads
	workloadNames := []string{"frontend", "backend", "worker"}

	for _, ns := range plan.Spec.Namespaces {
		for _, name := range workloadNames {
			results = append(results, v1.WorkloadResult{
				Name:      fmt.Sprintf("deployment/%s", name),
				Namespace: ns,
				Status:    "Pending",
				Message:   "Awaiting migration",
			})
		}
	}

	return results
}

// ============================================================================
// SetupWithManager registers the reconciler with the controller manager.
// This wires up the event sources (watches) so that the reconciler is called
// whenever an SCCMigrationPlan resource changes.
// ============================================================================
func (r *SCCMigrationPlanReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		// Watch SCCMigrationPlan resources as the primary resource
		For(&v1.SCCMigrationPlan{}).
		// Set a sensible name for logging
		Named("sccmigrationplan").
		Complete(r)
}

// ============================================================================
// Ensure interface compliance at compile time
// ============================================================================
var _ reconcile.Reconciler = &SCCMigrationPlanReconciler{}

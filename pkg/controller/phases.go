// ============================================================================
// Package controller — Phase Definitions & Transitions
//
// This file defines the valid migration phases and the allowed transitions
// between them. The state machine ensures that migrations follow a strict
// lifecycle and cannot jump to invalid states.
//
// Phase Flow (with traffic shifting, Patent Claim 6):
//
//   Pending → Validating → Mirroring → TrafficShifting → Migrating → Completed
//                 ↓             ↓            ↓                ↓
//              Failed       Rollback     Rollback          Rollback
//                              ↓            ↓                ↓
//                           Failed       Failed            Failed
// ============================================================================
package controller

import (
	v1 "github.com/scc-orchestration/scc-poc/pkg/api/v1"
)

// ============================================================================
// Phase Transition Map
// ============================================================================

// validTransitions defines which phases can transition to which other phases.
// Each key is the current phase; the value is the set of phases it may move to.
var validTransitions = map[v1.MigrationPhase][]v1.MigrationPhase{
	// From Pending, we move to Validating (governance check).
	v1.PhasePending: {
		v1.PhaseValidating,
		v1.PhaseFailed, // immediate failure if spec is invalid
	},

	// From Validating, we either proceed to Mirroring or fail.
	v1.PhaseValidating: {
		v1.PhaseMirroring,
		v1.PhaseTrafficShifting, // skip mirroring if disabled, go to shifting
		v1.PhaseMigrating,      // skip mirroring+shifting if both disabled
		v1.PhaseFailed,
	},

	// From Mirroring, we advance to TrafficShifting or rollback if errors.
	v1.PhaseMirroring: {
		v1.PhaseTrafficShifting,
		v1.PhaseMigrating, // skip shifting if not configured
		v1.PhaseRollback,
		v1.PhaseFailed,
	},

	// From TrafficShifting, we advance to Migrating or rollback (Claim 6).
	v1.PhaseTrafficShifting: {
		v1.PhaseMigrating,
		v1.PhaseRollback,
		v1.PhaseFailed,
	},

	// From Migrating, we complete or rollback.
	v1.PhaseMigrating: {
		v1.PhaseCompleted,
		v1.PhaseRollback,
		v1.PhaseFailed,
	},

	// From Rollback, the only terminal state is Failed (requires new plan).
	v1.PhaseRollback: {
		v1.PhaseFailed,
	},

	// Completed and Failed are terminal states — no transitions allowed.
	v1.PhaseCompleted: {},
	v1.PhaseFailed:    {},
}

// ============================================================================
// Transition Helpers
// ============================================================================

// IsValidTransition checks whether moving from 'current' to 'next' phase
// is allowed by the state machine.
func IsValidTransition(current, next v1.MigrationPhase) bool {
	allowed, ok := validTransitions[current]
	if !ok {
		return false
	}
	for _, phase := range allowed {
		if phase == next {
			return true
		}
	}
	return false
}

// IsTerminalPhase returns true if the given phase is a terminal state
// (i.e., no further transitions are possible).
func IsTerminalPhase(phase v1.MigrationPhase) bool {
	return phase == v1.PhaseCompleted || phase == v1.PhaseFailed
}

// PhaseRequiresMirroring returns true if the migration plan should enter
// the Mirroring phase based on its configuration.
func PhaseRequiresMirroring(spec v1.SCCMigrationPlanSpec) bool {
	return spec.EnableTrafficMirroring
}

// ShouldAutoRollback returns true if the failure percentage exceeds the
// configured threshold and auto-rollback is enabled.
func ShouldAutoRollback(spec v1.SCCMigrationPlanSpec, status v1.SCCMigrationPlanStatus) bool {
	// Guard: auto-rollback must be enabled
	if !spec.AutoRollbackOnFailure {
		return false
	}

	// Guard: we need at least some workloads to calculate a percentage
	if status.TotalWorkloads == 0 {
		return false
	}

	// Calculate the failure percentage
	failurePct := (status.FailedWorkloads * 100) / status.TotalWorkloads

	// Compare against the configured threshold (default 0 means any failure triggers rollback)
	return failurePct >= spec.MaxFailurePercentage
}

package controller

import (
	"testing"

	v1 "github.com/scc-orchestration/scc-poc/pkg/api/v1"
)

// ============================================================================
// IsValidTransition
// ============================================================================

func TestIsValidTransition(t *testing.T) {
	tests := []struct {
		name    string
		current v1.MigrationPhase
		next    v1.MigrationPhase
		want    bool
	}{
		// Valid forward transitions
		{"Pending→Validating", v1.PhasePending, v1.PhaseValidating, true},
		{"Pending→Failed", v1.PhasePending, v1.PhaseFailed, true},
		{"Validating→Mirroring", v1.PhaseValidating, v1.PhaseMirroring, true},
		{"Validating→TrafficShifting", v1.PhaseValidating, v1.PhaseTrafficShifting, true},
		{"Validating→Migrating", v1.PhaseValidating, v1.PhaseMigrating, true},
		{"Validating→Failed", v1.PhaseValidating, v1.PhaseFailed, true},
		{"Mirroring→TrafficShifting", v1.PhaseMirroring, v1.PhaseTrafficShifting, true},
		{"Mirroring→Migrating", v1.PhaseMirroring, v1.PhaseMigrating, true},
		{"Mirroring→Rollback", v1.PhaseMirroring, v1.PhaseRollback, true},
		{"TrafficShifting→Migrating", v1.PhaseTrafficShifting, v1.PhaseMigrating, true},
		{"TrafficShifting→Rollback", v1.PhaseTrafficShifting, v1.PhaseRollback, true},
		{"Migrating→Completed", v1.PhaseMigrating, v1.PhaseCompleted, true},
		{"Migrating→Rollback", v1.PhaseMigrating, v1.PhaseRollback, true},
		{"Rollback→Failed", v1.PhaseRollback, v1.PhaseFailed, true},

		// Invalid transitions
		{"Pending→Completed", v1.PhasePending, v1.PhaseCompleted, false},
		{"Pending→Migrating", v1.PhasePending, v1.PhaseMigrating, false},
		{"Completed→Pending", v1.PhaseCompleted, v1.PhasePending, false},
		{"Completed→Validating", v1.PhaseCompleted, v1.PhaseValidating, false},
		{"Failed→Pending", v1.PhaseFailed, v1.PhasePending, false},
		{"Failed→Validating", v1.PhaseFailed, v1.PhaseValidating, false},
		{"Migrating→Validating", v1.PhaseMigrating, v1.PhaseValidating, false},
		{"Rollback→Completed", v1.PhaseRollback, v1.PhaseCompleted, false},
		{"TrafficShifting→Validating", v1.PhaseTrafficShifting, v1.PhaseValidating, false},

		// Unknown phase
		{"Unknown→Validating", v1.MigrationPhase("Unknown"), v1.PhaseValidating, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := IsValidTransition(tt.current, tt.next)
			if got != tt.want {
				t.Errorf("IsValidTransition(%q, %q) = %v, want %v",
					tt.current, tt.next, got, tt.want)
			}
		})
	}
}

// ============================================================================
// IsTerminalPhase
// ============================================================================

func TestIsTerminalPhase(t *testing.T) {
	tests := []struct {
		phase v1.MigrationPhase
		want  bool
	}{
		{v1.PhaseCompleted, true},
		{v1.PhaseFailed, true},
		{v1.PhasePending, false},
		{v1.PhaseValidating, false},
		{v1.PhaseMirroring, false},
		{v1.PhaseTrafficShifting, false},
		{v1.PhaseMigrating, false},
		{v1.PhaseRollback, false},
	}

	for _, tt := range tests {
		t.Run(string(tt.phase), func(t *testing.T) {
			got := IsTerminalPhase(tt.phase)
			if got != tt.want {
				t.Errorf("IsTerminalPhase(%q) = %v, want %v", tt.phase, got, tt.want)
			}
		})
	}
}

// ============================================================================
// PhaseRequiresMirroring
// ============================================================================

func TestPhaseRequiresMirroring(t *testing.T) {
	tests := []struct {
		name      string
		mirroring bool
		want      bool
	}{
		{"mirroring enabled", true, true},
		{"mirroring disabled", false, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := v1.SCCMigrationPlanSpec{
				EnableTrafficMirroring: tt.mirroring,
			}
			got := PhaseRequiresMirroring(&spec)
			if got != tt.want {
				t.Errorf("PhaseRequiresMirroring() = %v, want %v", got, tt.want)
			}
		})
	}
}

// ============================================================================
// ShouldAutoRollback
// ============================================================================

func TestShouldAutoRollback(t *testing.T) {
	tests := []struct {
		name            string
		autoRollback    bool
		maxFailurePct   int
		totalWorkloads  int
		failedWorkloads int
		want            bool
	}{
		{
			name:            "auto-rollback disabled",
			autoRollback:    false,
			maxFailurePct:   10,
			totalWorkloads:  100,
			failedWorkloads: 50,
			want:            false,
		},
		{
			name:            "no workloads",
			autoRollback:    true,
			maxFailurePct:   10,
			totalWorkloads:  0,
			failedWorkloads: 0,
			want:            false,
		},
		{
			name:            "below threshold",
			autoRollback:    true,
			maxFailurePct:   20,
			totalWorkloads:  100,
			failedWorkloads: 10,
			want:            false,
		},
		{
			name:            "at threshold",
			autoRollback:    true,
			maxFailurePct:   10,
			totalWorkloads:  100,
			failedWorkloads: 10,
			want:            true,
		},
		{
			name:            "above threshold",
			autoRollback:    true,
			maxFailurePct:   10,
			totalWorkloads:  100,
			failedWorkloads: 25,
			want:            true,
		},
		{
			name:            "zero threshold any failure triggers rollback",
			autoRollback:    true,
			maxFailurePct:   0,
			totalWorkloads:  10,
			failedWorkloads: 1,
			want:            true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			spec := v1.SCCMigrationPlanSpec{
				AutoRollbackOnFailure: tt.autoRollback,
				MaxFailurePercentage:  tt.maxFailurePct,
			}
			status := v1.SCCMigrationPlanStatus{
				TotalWorkloads:  tt.totalWorkloads,
				FailedWorkloads: tt.failedWorkloads,
			}
			got := ShouldAutoRollback(&spec, &status)
			if got != tt.want {
				t.Errorf("ShouldAutoRollback() = %v, want %v", got, tt.want)
			}
		})
	}
}

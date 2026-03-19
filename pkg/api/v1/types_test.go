package v1

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ============================================================================
// MigrationPhase constants
// ============================================================================

func TestMigrationPhaseConstants(t *testing.T) {
	tests := []struct {
		phase MigrationPhase
		want  string
	}{
		{PhasePending, "Pending"},
		{PhaseValidating, "Validating"},
		{PhaseMirroring, "Mirroring"},
		{PhaseTrafficShifting, "TrafficShifting"},
		{PhaseMigrating, "Migrating"},
		{PhaseRollback, "Rollback"},
		{PhaseCompleted, "Completed"},
		{PhaseFailed, "Failed"},
	}

	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			if string(tt.phase) != tt.want {
				t.Errorf("MigrationPhase = %q, want %q", tt.phase, tt.want)
			}
		})
	}
}

// ============================================================================
// SCCMigrationPlanSpec
// ============================================================================

func TestSCCMigrationPlanSpec_Defaults(t *testing.T) {
	spec := SCCMigrationPlanSpec{
		SourceSCC:              "anyuid",
		TargetSCC:              "restricted",
		Namespaces:             []string{"default", "app-ns"},
		EnableTrafficMirroring: true,
		AutoRollbackOnFailure:  true,
		MaxFailurePercentage:   10,
	}

	if spec.SourceSCC != "anyuid" {
		t.Errorf("SourceSCC = %q, want %q", spec.SourceSCC, "anyuid")
	}
	if spec.TargetSCC != "restricted" {
		t.Errorf("TargetSCC = %q, want %q", spec.TargetSCC, "restricted")
	}
	if len(spec.Namespaces) != 2 {
		t.Errorf("len(Namespaces) = %d, want 2", len(spec.Namespaces))
	}
	if !spec.EnableTrafficMirroring {
		t.Error("EnableTrafficMirroring should be true")
	}
	if !spec.AutoRollbackOnFailure {
		t.Error("AutoRollbackOnFailure should be true")
	}
	if spec.MaxFailurePercentage != 10 {
		t.Errorf("MaxFailurePercentage = %d, want 10", spec.MaxFailurePercentage)
	}
	if spec.GovernanceOverride {
		t.Error("GovernanceOverride should default to false")
	}
}

func TestWorkloadSelector(t *testing.T) {
	sel := WorkloadSelector{
		MatchLabels: map[string]string{
			"app": "my-app",
			"env": "production",
		},
	}

	if len(sel.MatchLabels) != 2 {
		t.Errorf("len(MatchLabels) = %d, want 2", len(sel.MatchLabels))
	}
	if sel.MatchLabels["app"] != "my-app" {
		t.Errorf("MatchLabels[app] = %q, want %q", sel.MatchLabels["app"], "my-app")
	}
}

// ============================================================================
// SCCMigrationPlanStatus
// ============================================================================

func TestSCCMigrationPlanStatus_PhaseTracking(t *testing.T) {
	now := metav1.Now()
	status := SCCMigrationPlanStatus{
		Phase:              PhaseValidating,
		Message:            "Validating governance policies",
		StartTime:          &now,
		TotalWorkloads:     10,
		MigratedWorkloads:  0,
		FailedWorkloads:    0,
		GovernanceApproved: true,
		RiskScore:          0.35,
		RiskLevel:          "Medium",
	}

	if status.Phase != PhaseValidating {
		t.Errorf("Phase = %q, want %q", status.Phase, PhaseValidating)
	}
	if status.TotalWorkloads != 10 {
		t.Errorf("TotalWorkloads = %d, want 10", status.TotalWorkloads)
	}
	if !status.GovernanceApproved {
		t.Error("GovernanceApproved should be true")
	}
	if status.RiskScore != 0.35 {
		t.Errorf("RiskScore = %f, want 0.35", status.RiskScore)
	}
}

func TestSCCMigrationPlanStatus_TrafficShifting(t *testing.T) {
	status := SCCMigrationPlanStatus{
		Phase:                  PhaseTrafficShifting,
		TrafficShiftPercentage: 50,
		ActiveSCCVersions:      []string{"anyuid", "restricted"},
	}

	if status.TrafficShiftPercentage != 50 {
		t.Errorf("TrafficShiftPercentage = %d, want 50", status.TrafficShiftPercentage)
	}
	if len(status.ActiveSCCVersions) != 2 {
		t.Errorf("len(ActiveSCCVersions) = %d, want 2", len(status.ActiveSCCVersions))
	}
}

// ============================================================================
// SCCVersionRecord
// ============================================================================

func TestSCCVersionRecord(t *testing.T) {
	now := metav1.Now()
	record := SCCVersionRecord{
		Version:     "restricted",
		Role:        "target",
		ActivatedAt: &now,
		Status:      "Active",
		PodCount:    5,
	}

	if record.Version != "restricted" {
		t.Errorf("Version = %q, want %q", record.Version, "restricted")
	}
	if record.Role != "target" {
		t.Errorf("Role = %q, want %q", record.Role, "target")
	}
	if record.DeactivatedAt != nil {
		t.Error("DeactivatedAt should be nil for active version")
	}
	if record.PodCount != 5 {
		t.Errorf("PodCount = %d, want 5", record.PodCount)
	}
}

// ============================================================================
// PodMigrationRecord
// ============================================================================

func TestPodMigrationRecord(t *testing.T) {
	now := metav1.Now()
	record := PodMigrationRecord{
		PodName:        "my-app-pod-abc123",
		Namespace:      "production",
		FromSCC:        "anyuid",
		ToSCC:          "restricted",
		ServiceAccount: "my-app-sa",
		MutatedAt:      &now,
		Status:         "Mutated",
		Reason:         "Active migration plan approved by governance",
	}

	if record.PodName != "my-app-pod-abc123" {
		t.Errorf("PodName = %q, want %q", record.PodName, "my-app-pod-abc123")
	}
	if record.FromSCC != "anyuid" {
		t.Errorf("FromSCC = %q, want %q", record.FromSCC, "anyuid")
	}
	if record.ToSCC != "restricted" {
		t.Errorf("ToSCC = %q, want %q", record.ToSCC, "restricted")
	}
	if record.Status != "Mutated" {
		t.Errorf("Status = %q, want %q", record.Status, "Mutated")
	}
}

// ============================================================================
// WorkloadResult
// ============================================================================

func TestWorkloadResult(t *testing.T) {
	now := metav1.Now()
	result := WorkloadResult{
		Name:       "deployment/my-app",
		Namespace:  "production",
		Status:     "Success",
		Message:    "Migrated successfully",
		MigratedAt: &now,
	}

	if result.Name != "deployment/my-app" {
		t.Errorf("Name = %q, want %q", result.Name, "deployment/my-app")
	}
	if result.Status != "Success" {
		t.Errorf("Status = %q, want %q", result.Status, "Success")
	}
	if result.MigratedAt == nil {
		t.Error("MigratedAt should not be nil")
	}
}

// ============================================================================
// SCCMigrationPlan — Full Resource
// ============================================================================

func TestSCCMigrationPlan_FullResource(t *testing.T) {
	plan := SCCMigrationPlan{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-migration",
			Namespace: "scc-system",
		},
		Spec: SCCMigrationPlanSpec{
			SourceSCC:              "anyuid",
			TargetSCC:              "restricted",
			Namespaces:             []string{"default"},
			EnableTrafficMirroring: true,
			AutoRollbackOnFailure:  true,
		},
		Status: SCCMigrationPlanStatus{
			Phase: PhasePending,
		},
	}

	if plan.Name != "test-migration" {
		t.Errorf("Name = %q, want %q", plan.Name, "test-migration")
	}
	if plan.Spec.SourceSCC != "anyuid" {
		t.Errorf("Spec.SourceSCC = %q, want %q", plan.Spec.SourceSCC, "anyuid")
	}
	if plan.Status.Phase != PhasePending {
		t.Errorf("Status.Phase = %q, want %q", plan.Status.Phase, PhasePending)
	}
}

func TestSCCMigrationPlanList(t *testing.T) {
	list := SCCMigrationPlanList{
		Items: []SCCMigrationPlan{
			{ObjectMeta: metav1.ObjectMeta{Name: "plan-1"}},
			{ObjectMeta: metav1.ObjectMeta{Name: "plan-2"}},
		},
	}

	if len(list.Items) != 2 {
		t.Errorf("len(Items) = %d, want 2", len(list.Items))
	}
	if list.Items[0].Name != "plan-1" {
		t.Errorf("Items[0].Name = %q, want %q", list.Items[0].Name, "plan-1")
	}
}

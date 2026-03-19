package v1

import (
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ============================================================================
// DeepCopy — SCCMigrationPlan
// ============================================================================

func TestSCCMigrationPlan_DeepCopy(t *testing.T) {
	now := metav1.Now()
	original := &SCCMigrationPlan{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "test-plan",
			Namespace: "scc-system",
		},
		Spec: SCCMigrationPlanSpec{
			SourceSCC:              "anyuid",
			TargetSCC:              "restricted",
			Namespaces:             []string{"ns-a", "ns-b"},
			EnableTrafficMirroring: true,
			AutoRollbackOnFailure:  true,
			MaxFailurePercentage:   15,
			WorkloadSelectors: []WorkloadSelector{
				{MatchLabels: map[string]string{"app": "web"}},
			},
		},
		Status: SCCMigrationPlanStatus{
			Phase:                PhaseValidating,
			Message:              "Validating...",
			StartTime:            &now,
			TotalWorkloads:       10,
			MigratedWorkloads:    3,
			GovernanceApproved:   true,
			RiskScore:            0.42,
			RiskLevel:            "Medium",
			GovernanceViolations: []string{"warning-1"},
			ActiveSCCVersions:    []string{"anyuid", "restricted"},
		},
	}

	copied := original.DeepCopy()

	// Verify it's a different pointer
	if copied == original {
		t.Fatal("DeepCopy returned same pointer")
	}

	// Verify fields match
	if copied.Name != original.Name {
		t.Errorf("Name = %q, want %q", copied.Name, original.Name)
	}
	if copied.Spec.SourceSCC != original.Spec.SourceSCC {
		t.Errorf("Spec.SourceSCC = %q, want %q", copied.Spec.SourceSCC, original.Spec.SourceSCC)
	}
	if copied.Status.Phase != original.Status.Phase {
		t.Errorf("Status.Phase = %q, want %q", copied.Status.Phase, original.Status.Phase)
	}
	if copied.Status.RiskScore != original.Status.RiskScore {
		t.Errorf("Status.RiskScore = %f, want %f", copied.Status.RiskScore, original.Status.RiskScore)
	}

	// Verify slice isolation — modifying original shouldn't affect copy
	original.Spec.Namespaces[0] = "modified"
	if copied.Spec.Namespaces[0] == "modified" {
		t.Error("DeepCopy did not isolate Spec.Namespaces slice")
	}

	original.Status.GovernanceViolations[0] = "modified"
	if copied.Status.GovernanceViolations[0] == "modified" {
		t.Error("DeepCopy did not isolate Status.GovernanceViolations slice")
	}

	original.Status.ActiveSCCVersions[0] = "modified"
	if copied.Status.ActiveSCCVersions[0] == "modified" {
		t.Error("DeepCopy did not isolate Status.ActiveSCCVersions slice")
	}

	// Verify map isolation
	original.Spec.WorkloadSelectors[0].MatchLabels["app"] = "modified"
	if copied.Spec.WorkloadSelectors[0].MatchLabels["app"] == "modified" {
		t.Error("DeepCopy did not isolate WorkloadSelector.MatchLabels map")
	}
}

func TestSCCMigrationPlan_DeepCopy_Nil(t *testing.T) {
	var plan *SCCMigrationPlan
	if plan.DeepCopy() != nil {
		t.Error("DeepCopy of nil should return nil")
	}
}

// ============================================================================
// DeepCopyObject
// ============================================================================

func TestSCCMigrationPlan_DeepCopyObject(t *testing.T) {
	plan := &SCCMigrationPlan{
		ObjectMeta: metav1.ObjectMeta{Name: "test"},
		Spec:       SCCMigrationPlanSpec{SourceSCC: "anyuid"},
	}

	obj := plan.DeepCopyObject()
	if obj == nil {
		t.Fatal("DeepCopyObject returned nil")
	}

	copied, ok := obj.(*SCCMigrationPlan)
	if !ok {
		t.Fatal("DeepCopyObject did not return *SCCMigrationPlan")
	}
	if copied.Name != "test" {
		t.Errorf("Name = %q, want %q", copied.Name, "test")
	}
}

func TestSCCMigrationPlan_DeepCopyObject_Nil(t *testing.T) {
	var plan *SCCMigrationPlan
	if plan.DeepCopyObject() != nil {
		t.Error("DeepCopyObject of nil should return nil")
	}
}

func TestSCCMigrationPlanList_DeepCopyObject(t *testing.T) {
	list := &SCCMigrationPlanList{
		Items: []SCCMigrationPlan{
			{ObjectMeta: metav1.ObjectMeta{Name: "plan-1"}},
		},
	}

	obj := list.DeepCopyObject()
	if obj == nil {
		t.Fatal("DeepCopyObject returned nil")
	}

	copied, ok := obj.(*SCCMigrationPlanList)
	if !ok {
		t.Fatal("DeepCopyObject did not return *SCCMigrationPlanList")
	}
	if len(copied.Items) != 1 {
		t.Errorf("len(Items) = %d, want 1", len(copied.Items))
	}
}

func TestSCCMigrationPlanList_DeepCopyObject_Nil(t *testing.T) {
	var list *SCCMigrationPlanList
	if list.DeepCopyObject() != nil {
		t.Error("DeepCopyObject of nil should return nil")
	}
}

// ============================================================================
// DeepCopy — SCCMigrationPlanSpec
// ============================================================================

func TestSCCMigrationPlanSpec_DeepCopy(t *testing.T) {
	original := SCCMigrationPlanSpec{
		SourceSCC:  "privileged",
		TargetSCC:  "restricted",
		Namespaces: []string{"ns-1", "ns-2"},
		WorkloadSelectors: []WorkloadSelector{
			{MatchLabels: map[string]string{"tier": "frontend"}},
		},
		EnableTrafficMirroring: true,
		AutoRollbackOnFailure:  true,
		MaxFailurePercentage:   20,
	}

	var copied SCCMigrationPlanSpec
	original.DeepCopyInto(&copied)

	// Verify fields
	if copied.SourceSCC != "privileged" {
		t.Errorf("SourceSCC = %q, want %q", copied.SourceSCC, "privileged")
	}
	if len(copied.Namespaces) != 2 {
		t.Errorf("len(Namespaces) = %d, want 2", len(copied.Namespaces))
	}

	// Verify isolation
	original.Namespaces[0] = "modified"
	if copied.Namespaces[0] == "modified" {
		t.Error("DeepCopyInto did not isolate Namespaces slice")
	}
}

// ============================================================================
// DeepCopy — SCCMigrationPlanStatus with time pointers
// ============================================================================

func TestSCCMigrationPlanStatus_DeepCopy_TimePointers(t *testing.T) {
	now := metav1.Now()
	original := SCCMigrationPlanStatus{
		Phase:           PhaseMirroring,
		StartTime:       &now,
		CompletionTime:  nil,
		MirrorStartTime: &now,
	}

	var copied SCCMigrationPlanStatus
	original.DeepCopyInto(&copied)

	// Verify time pointers are separate
	if copied.StartTime == original.StartTime {
		t.Error("StartTime pointer was not deep-copied")
	}
	if copied.MirrorStartTime == original.MirrorStartTime {
		t.Error("MirrorStartTime pointer was not deep-copied")
	}
	if copied.CompletionTime != nil {
		t.Error("CompletionTime should be nil")
	}
}

// ============================================================================
// DeepCopy — SCCVersionRecord
// ============================================================================

func TestSCCVersionRecord_DeepCopy(t *testing.T) {
	now := metav1.Now()
	original := SCCVersionRecord{
		Version:     "anyuid",
		Role:        "source",
		ActivatedAt: &now,
		Status:      "Active",
		PodCount:    10,
	}

	var copied SCCVersionRecord
	original.DeepCopyInto(&copied)

	if copied.Version != "anyuid" {
		t.Errorf("Version = %q, want %q", copied.Version, "anyuid")
	}
	if copied.ActivatedAt == original.ActivatedAt {
		t.Error("ActivatedAt pointer was not deep-copied")
	}
}

// ============================================================================
// DeepCopy — PodMigrationRecord
// ============================================================================

func TestPodMigrationRecord_DeepCopy(t *testing.T) {
	now := metav1.Now()
	original := PodMigrationRecord{
		PodName:        "test-pod",
		Namespace:      "default",
		FromSCC:        "anyuid",
		ToSCC:          "restricted",
		ServiceAccount: "default",
		MutatedAt:      &now,
		Status:         "Mutated",
		Reason:         "Migration active",
	}

	var copied PodMigrationRecord
	original.DeepCopyInto(&copied)

	if copied.PodName != "test-pod" {
		t.Errorf("PodName = %q, want %q", copied.PodName, "test-pod")
	}
	if copied.MutatedAt == original.MutatedAt {
		t.Error("MutatedAt pointer was not deep-copied")
	}
}

// ============================================================================
// DeepCopy — WorkloadResult
// ============================================================================

func TestWorkloadResult_DeepCopy(t *testing.T) {
	now := metav1.Now()
	original := WorkloadResult{
		Name:       "deployment/app",
		Namespace:  "production",
		Status:     "Success",
		MigratedAt: &now,
	}

	var copied WorkloadResult
	original.DeepCopyInto(&copied)

	if copied.Name != "deployment/app" {
		t.Errorf("Name = %q, want %q", copied.Name, "deployment/app")
	}
	if copied.MigratedAt == original.MigratedAt {
		t.Error("MigratedAt pointer was not deep-copied")
	}
}

// ============================================================================
// DeepCopy — WorkloadSelector map isolation
// ============================================================================

func TestWorkloadSelector_DeepCopy(t *testing.T) {
	original := WorkloadSelector{
		MatchLabels: map[string]string{"env": "prod", "tier": "web"},
	}

	var copied WorkloadSelector
	original.DeepCopyInto(&copied)

	if len(copied.MatchLabels) != 2 {
		t.Errorf("len(MatchLabels) = %d, want 2", len(copied.MatchLabels))
	}

	// Modify original — copy should be unaffected
	original.MatchLabels["env"] = "staging"
	if copied.MatchLabels["env"] == "staging" {
		t.Error("DeepCopyInto did not isolate MatchLabels map")
	}
}

func TestWorkloadSelector_DeepCopy_NilMap(t *testing.T) {
	original := WorkloadSelector{}
	var copied WorkloadSelector
	original.DeepCopyInto(&copied)

	if copied.MatchLabels != nil {
		t.Error("MatchLabels should be nil when original is nil")
	}
}

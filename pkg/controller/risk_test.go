package controller

import (
	"testing"
	"time"

	v1 "github.com/scc-orchestration/scc-poc/pkg/api/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// ============================================================================
// sccPrivilegeGap
// ============================================================================

func TestSccPrivilegeGap(t *testing.T) {
	tests := []struct {
		name   string
		source string
		target string
		want   float64
	}{
		{"privileged→restricted (max gap)", "privileged", "restricted", 1.0},
		{"restricted→privileged (max gap)", "restricted", "privileged", 1.0},
		{"anyuid→restricted", "anyuid", "restricted", 2.0 / 3.0},
		{"privileged→anyuid", "privileged", "anyuid", 1.0 / 3.0},
		{"nonroot→restricted", "nonroot", "restricted", 1.0 / 3.0},
		{"same SCC", "restricted", "restricted", 0.0},
		{"unknown source", "custom-scc", "restricted", 0.5},
		{"unknown target", "anyuid", "custom-scc", 0.5},
		{"both unknown", "custom-a", "custom-b", 0.5},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sccPrivilegeGap(tt.source, tt.target)
			if !floatEqual(got, tt.want, 0.001) {
				t.Errorf("sccPrivilegeGap(%q, %q) = %f, want %f",
					tt.source, tt.target, got, tt.want)
			}
		})
	}
}

// ============================================================================
// normaliseWorkloadCount
// ============================================================================

func TestNormaliseWorkloadCount(t *testing.T) {
	tests := []struct {
		name  string
		count int
		want  float64
		cmp   string // "eq", "lt", "gt"
	}{
		{"zero workloads", 0, 0.0, "eq"},
		{"negative workloads", -5, 0.0, "eq"},
		{"one workload", 1, 0.0, "eq"},
		{"100 workloads", 100, 1.0, "eq"},
		{"10 workloads (between 0 and 1)", 10, 0.5, "gt"},
		{"1000 workloads (capped at 1)", 1000, 1.0, "eq"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := normaliseWorkloadCount(tt.count)
			switch tt.cmp {
			case "eq":
				if !floatEqual(got, tt.want, 0.001) {
					t.Errorf("normaliseWorkloadCount(%d) = %f, want %f", tt.count, got, tt.want)
				}
			case "gt":
				if got <= 0 || got >= 1 {
					t.Errorf("normaliseWorkloadCount(%d) = %f, want between 0 and 1", tt.count, got)
				}
			}
		})
	}
}

// ============================================================================
// namespaceCriticality
// ============================================================================

func TestNamespaceCriticality(t *testing.T) {
	tests := []struct {
		name       string
		namespaces []string
		want       float64
	}{
		{"kube-system is critical", []string{"kube-system"}, 1.0},
		{"istio-system is critical", []string{"istio-system"}, 1.0},
		{"default is critical", []string{"default"}, 1.0},
		{"openshift prefix", []string{"openshift-monitoring"}, 0.8},
		{"kube prefix", []string{"kube-public"}, 0.8},
		{"regular namespace", []string{"my-app"}, 0.0},
		{"mixed namespaces takes max", []string{"my-app", "kube-system"}, 1.0},
		{"empty namespaces", []string{}, 0.0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := namespaceCriticality(tt.namespaces)
			if !floatEqual(got, tt.want, 0.001) {
				t.Errorf("namespaceCriticality(%v) = %f, want %f",
					tt.namespaces, got, tt.want)
			}
		})
	}
}

// ============================================================================
// classifyRisk
// ============================================================================

func TestClassifyRisk(t *testing.T) {
	tests := []struct {
		score float64
		want  RiskLevel
	}{
		{0.0, RiskLow},
		{0.10, RiskLow},
		{0.24, RiskLow},
		{0.25, RiskMedium},
		{0.49, RiskMedium},
		{0.50, RiskHigh},
		{0.74, RiskHigh},
		{0.75, RiskCritical},
		{1.0, RiskCritical},
	}

	for _, tt := range tests {
		t.Run(string(tt.want), func(t *testing.T) {
			got := classifyRisk(tt.score)
			if got != tt.want {
				t.Errorf("classifyRisk(%f) = %q, want %q", tt.score, got, tt.want)
			}
		})
	}
}

// ============================================================================
// recommendRolloutParams
// ============================================================================

func TestRecommendRolloutParams(t *testing.T) {
	tests := []struct {
		name            string
		riskScore       float64
		totalWorkloads  int
		wantMinBatch    int
		wantMaxBatch    int
		wantMinDelay    time.Duration
	}{
		{
			name:           "low risk — all at once",
			riskScore:      0.1,
			totalWorkloads: 10,
			wantMinBatch:   10,
			wantMaxBatch:   10,
			wantMinDelay:   10 * time.Second,
		},
		{
			name:           "medium risk — half",
			riskScore:      0.3,
			totalWorkloads: 10,
			wantMinBatch:   5,
			wantMaxBatch:   5,
			wantMinDelay:   30 * time.Second,
		},
		{
			name:           "high risk — one third",
			riskScore:      0.6,
			totalWorkloads: 9,
			wantMinBatch:   3,
			wantMaxBatch:   3,
			wantMinDelay:   60 * time.Second,
		},
		{
			name:           "critical risk — one at a time",
			riskScore:      0.9,
			totalWorkloads: 100,
			wantMinBatch:   1,
			wantMaxBatch:   1,
			wantMinDelay:   120 * time.Second,
		},
		{
			name:           "zero workloads",
			riskScore:      0.5,
			totalWorkloads: 0,
			wantMinBatch:   1,
			wantMaxBatch:   1,
			wantMinDelay:   30 * time.Second,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			batchSize, delay := recommendRolloutParams(tt.riskScore, tt.totalWorkloads)
			if batchSize < tt.wantMinBatch || batchSize > tt.wantMaxBatch {
				t.Errorf("batchSize = %d, want [%d, %d]",
					batchSize, tt.wantMinBatch, tt.wantMaxBatch)
			}
			if delay < tt.wantMinDelay {
				t.Errorf("delay = %v, want >= %v", delay, tt.wantMinDelay)
			}
		})
	}
}

// ============================================================================
// RiskEngine.Assess — Integration
// ============================================================================

func TestRiskEngine_Assess(t *testing.T) {
	engine := NewRiskEngine()

	t.Run("low risk migration", func(t *testing.T) {
		plan := &v1.SCCMigrationPlan{
			Spec: v1.SCCMigrationPlanSpec{
				SourceSCC:  "anyuid",
				TargetSCC:  "nonroot",
				Namespaces: []string{"my-app"},
			},
			Status: v1.SCCMigrationPlanStatus{
				TotalWorkloads: 2,
			},
		}

		result := engine.Assess(plan)
		if result == nil {
			t.Fatal("Assess returned nil")
		}
		if result.Score < 0 || result.Score > 1 {
			t.Errorf("Score = %f, want [0, 1]", result.Score)
		}
		if len(result.Factors) != 6 {
			t.Errorf("len(Factors) = %d, want 6", len(result.Factors))
		}
		if result.RecommendedBatchSize < 1 {
			t.Errorf("RecommendedBatchSize = %d, want >= 1", result.RecommendedBatchSize)
		}
		if result.Summary == "" {
			t.Error("Summary should not be empty")
		}
	})

	t.Run("high risk migration — privileged to restricted in kube-system", func(t *testing.T) {
		plan := &v1.SCCMigrationPlan{
			Spec: v1.SCCMigrationPlanSpec{
				SourceSCC:  "privileged",
				TargetSCC:  "restricted",
				Namespaces: []string{"kube-system"},
			},
			Status: v1.SCCMigrationPlanStatus{
				TotalWorkloads:       100,
				GovernanceViolations: []string{"violation-1", "violation-2"},
			},
		}

		result := engine.Assess(plan)
		if result.Score < 0.4 {
			t.Errorf("Expected high risk score, got %f", result.Score)
		}
	})

	t.Run("governance violations increase risk", func(t *testing.T) {
		planClean := &v1.SCCMigrationPlan{
			Spec: v1.SCCMigrationPlanSpec{
				SourceSCC:  "anyuid",
				TargetSCC:  "restricted",
				Namespaces: []string{"app-ns"},
			},
			Status: v1.SCCMigrationPlanStatus{
				TotalWorkloads: 5,
			},
		}
		planViolated := &v1.SCCMigrationPlan{
			Spec: v1.SCCMigrationPlanSpec{
				SourceSCC:  "anyuid",
				TargetSCC:  "restricted",
				Namespaces: []string{"app-ns"},
			},
			Status: v1.SCCMigrationPlanStatus{
				TotalWorkloads:       5,
				GovernanceViolations: []string{"v1", "v2", "v3", "v4"},
			},
		}

		resultClean := engine.Assess(planClean)
		resultViolated := engine.Assess(planViolated)

		if resultViolated.Score <= resultClean.Score {
			t.Errorf("Violations should increase risk: clean=%f, violated=%f",
				resultClean.Score, resultViolated.Score)
		}
	})
}

func TestRiskEngine_Assess_FactorNames(t *testing.T) {
	engine := NewRiskEngine()
	plan := &v1.SCCMigrationPlan{
		Spec: v1.SCCMigrationPlanSpec{
			SourceSCC:  "anyuid",
			TargetSCC:  "restricted",
			Namespaces: []string{"default"},
		},
	}

	result := engine.Assess(plan)
	expectedFactors := []string{
		"scc-privilege-gap",
		"workload-blast-radius",
		"namespace-criticality",
		"historical-failure-rate",
		"time-of-day",
		"governance-violations",
	}

	for i, expected := range expectedFactors {
		if i >= len(result.Factors) {
			t.Errorf("Missing factor at index %d: %s", i, expected)
			continue
		}
		if result.Factors[i].Name != expected {
			t.Errorf("Factor[%d].Name = %q, want %q", i, result.Factors[i].Name, expected)
		}
	}
}

func TestRiskEngine_HistoricalFailureRate(t *testing.T) {
	engine := NewRiskEngine()
	if engine.HistoricalFailureRate != 0.05 {
		t.Errorf("Default HistoricalFailureRate = %f, want 0.05",
			engine.HistoricalFailureRate)
	}

	engine.HistoricalFailureRate = 0.5
	plan := &v1.SCCMigrationPlan{
		Spec: v1.SCCMigrationPlanSpec{
			SourceSCC:  "anyuid",
			TargetSCC:  "restricted",
			Namespaces: []string{"app"},
		},
		Status: v1.SCCMigrationPlanStatus{TotalWorkloads: 5},
	}

	result := engine.Assess(plan)
	// With 50% failure rate, the historical-failure-rate factor should contribute more
	for _, f := range result.Factors {
		if f.Name == "historical-failure-rate" {
			if !floatEqual(f.RawScore, 0.5, 0.001) {
				t.Errorf("historical-failure-rate RawScore = %f, want 0.5", f.RawScore)
			}
			break
		}
	}
}

// ============================================================================
// RiskAssessment struct
// ============================================================================

func TestNewRiskEngine(t *testing.T) {
	engine := NewRiskEngine()
	if engine == nil {
		t.Fatal("NewRiskEngine returned nil")
	}
}

func TestRiskAssessment_FieldAccess(t *testing.T) {
	now := metav1.Now()
	_ = now // suppress unused

	assessment := &RiskAssessment{
		Score: 0.42,
		Level: RiskMedium,
		Factors: []RiskFactor{
			{Name: "test", RawScore: 0.5, Weight: 0.3, Contribution: 0.15},
		},
		RecommendedBatchSize: 5,
		RecommendedDelay:     30 * time.Second,
		Summary:              "Test summary",
	}

	if assessment.Score != 0.42 {
		t.Errorf("Score = %f, want 0.42", assessment.Score)
	}
	if assessment.Level != RiskMedium {
		t.Errorf("Level = %q, want %q", assessment.Level, RiskMedium)
	}
	if len(assessment.Factors) != 1 {
		t.Errorf("len(Factors) = %d, want 1", len(assessment.Factors))
	}
}

// ============================================================================
// Helper
// ============================================================================

func floatEqual(a, b, epsilon float64) bool {
	diff := a - b
	if diff < 0 {
		diff = -diff
	}
	return diff < epsilon
}

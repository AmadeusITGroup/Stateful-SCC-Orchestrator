// ============================================================================
// Package controller — ML-Based Risk Analytics Engine (Patent Claim 3)
//
// This module implements the risk prediction and rollout optimisation
// described in the patent:
//
//   "The stateful migration orchestrator uses machine learning models
//    trained on cluster telemetry data to predict migration risk levels
//    and dynamically adjust rollout sequences."
//
// In this PoC the "ML model" is a weighted scoring algorithm that combines
// multiple risk signals. In production this would be replaced with a trained
// model served via an inference endpoint (e.g. TensorFlow Serving, Seldon).
//
// Risk Signals Evaluated:
//   1. SCC privilege gap         — how large is the privilege delta?
//   2. Workload count            — more workloads = higher blast radius.
//   3. Namespace criticality     — system namespaces score higher.
//   4. Historical failure rate   — past failures increase risk.
//   5. Time-of-day factor        — off-peak hours are lower risk.
//   6. Governance violations     — prior violations raise the score.
// ============================================================================
package controller

import (
	"fmt"
	"math"
	"time"

	v1 "github.com/scc-orchestration/scc-poc/pkg/api/v1"
)

// ============================================================================
// Risk Levels
// ============================================================================

// RiskLevel categorises the overall migration risk.
type RiskLevel string

const (
	RiskLow      RiskLevel = "Low"
	RiskMedium   RiskLevel = "Medium"
	RiskHigh     RiskLevel = "High"
	RiskCritical RiskLevel = "Critical"
)

// ============================================================================
// Risk Assessment Result
// ============================================================================

// RiskAssessment is the output of the risk scoring engine.
type RiskAssessment struct {
	// Score is the overall risk score from 0.0 (safest) to 1.0 (riskiest).
	Score float64

	// Level is the categorised risk level.
	Level RiskLevel

	// Factors lists the individual risk factors and their contributions.
	Factors []RiskFactor

	// RecommendedBatchSize is the suggested number of workloads to migrate
	// per rollout batch, adjusted based on risk.
	RecommendedBatchSize int

	// RecommendedDelay is the suggested delay between batches.
	RecommendedDelay time.Duration

	// Summary is a human-readable explanation.
	Summary string
}

// RiskFactor is a single risk signal and its weighted contribution.
type RiskFactor struct {
	// Name is the signal name (e.g. "scc-privilege-gap").
	Name string

	// RawScore is the unweighted signal value (0.0–1.0).
	RawScore float64

	// Weight is the importance weight applied to this factor.
	Weight float64

	// Contribution is RawScore * Weight (the weighted contribution).
	Contribution float64

	// Description explains the factor.
	Description string
}

// ============================================================================
// Risk Scoring Engine
// ============================================================================

// RiskEngine predicts migration risk using a weighted scoring model.
// Patent Claim 3: "machine learning models trained on cluster telemetry data
// to predict migration risk levels."
type RiskEngine struct {
	// HistoricalFailureRate is the cluster-wide historical migration failure
	// rate (0.0–1.0). In production this would be queried from Prometheus.
	HistoricalFailureRate float64
}

// NewRiskEngine creates a new risk scoring engine.
func NewRiskEngine() *RiskEngine {
	return &RiskEngine{
		HistoricalFailureRate: 0.05, // Default 5% historical failure rate
	}
}

// ============================================================================
// Assess — Main Risk Scoring Function
// ============================================================================

// Assess evaluates the risk of a migration plan using a weighted scoring model.
// Each risk factor is scored 0.0–1.0 and weighted to produce an overall score.
//
// This implements the patent's ML-based risk analytics. In production, the
// raw factor scores would be fed into a trained model (gradient boosting,
// neural network, etc.) rather than using static weights.
func (e *RiskEngine) Assess(plan *v1.SCCMigrationPlan) *RiskAssessment {
	var factors []RiskFactor

	// -----------------------------------------------------------------------
	// Factor 1: SCC Privilege Gap
	// Migrating across larger privilege deltas is riskier.
	// -----------------------------------------------------------------------
	privGap := sccPrivilegeGap(plan.Spec.SourceSCC, plan.Spec.TargetSCC)
	factors = append(factors, RiskFactor{
		Name:        "scc-privilege-gap",
		RawScore:    privGap,
		Weight:      0.30,
		Description: fmt.Sprintf("Privilege delta: %s → %s", plan.Spec.SourceSCC, plan.Spec.TargetSCC),
	})

	// -----------------------------------------------------------------------
	// Factor 2: Workload Count (Blast Radius)
	// More workloads affected = higher blast radius.
	// -----------------------------------------------------------------------
	workloadScore := normaliseWorkloadCount(plan.Status.TotalWorkloads)
	factors = append(factors, RiskFactor{
		Name:        "workload-blast-radius",
		RawScore:    workloadScore,
		Weight:      0.20,
		Description: fmt.Sprintf("Total workloads: %d", plan.Status.TotalWorkloads),
	})

	// -----------------------------------------------------------------------
	// Factor 3: Namespace Criticality
	// System-critical namespaces score higher.
	// -----------------------------------------------------------------------
	nsScore := namespaceCriticality(plan.Spec.Namespaces)
	factors = append(factors, RiskFactor{
		Name:        "namespace-criticality",
		RawScore:    nsScore,
		Weight:      0.20,
		Description: fmt.Sprintf("Namespaces: %v", plan.Spec.Namespaces),
	})

	// -----------------------------------------------------------------------
	// Factor 4: Historical Failure Rate
	// Past failures in the cluster increase the risk prediction.
	// -----------------------------------------------------------------------
	factors = append(factors, RiskFactor{
		Name:        "historical-failure-rate",
		RawScore:    e.HistoricalFailureRate,
		Weight:      0.15,
		Description: fmt.Sprintf("Cluster failure rate: %.1f%%", e.HistoricalFailureRate*100),
	})

	// -----------------------------------------------------------------------
	// Factor 5: Time-of-Day (Change Window)
	// Off-peak hours (00:00–06:00) are lower risk.
	// -----------------------------------------------------------------------
	todScore := timeOfDayRisk()
	factors = append(factors, RiskFactor{
		Name:        "time-of-day",
		RawScore:    todScore,
		Weight:      0.10,
		Description: fmt.Sprintf("Current hour: %02d:00", time.Now().UTC().Hour()),
	})

	// -----------------------------------------------------------------------
	// Factor 6: Governance Violation History
	// If the plan already has violations, risk is higher.
	// -----------------------------------------------------------------------
	govScore := 0.0
	if len(plan.Status.GovernanceViolations) > 0 {
		govScore = math.Min(float64(len(plan.Status.GovernanceViolations))*0.25, 1.0)
	}
	factors = append(factors, RiskFactor{
		Name:        "governance-violations",
		RawScore:    govScore,
		Weight:      0.05,
		Description: fmt.Sprintf("Violations: %d", len(plan.Status.GovernanceViolations)),
	})

	// -----------------------------------------------------------------------
	// Compute weighted total
	// -----------------------------------------------------------------------
	totalScore := 0.0
	for i := range factors {
		factors[i].Contribution = factors[i].RawScore * factors[i].Weight
		totalScore += factors[i].Contribution
	}

	// Clamp to [0, 1]
	totalScore = math.Max(0, math.Min(1, totalScore))

	// -----------------------------------------------------------------------
	// Categorise risk level
	// -----------------------------------------------------------------------
	level := classifyRisk(totalScore)

	// -----------------------------------------------------------------------
	// Recommend rollout parameters based on risk
	// -----------------------------------------------------------------------
	batchSize, delay := recommendRolloutParams(totalScore, plan.Status.TotalWorkloads)

	return &RiskAssessment{
		Score:                totalScore,
		Level:                level,
		Factors:              factors,
		RecommendedBatchSize: batchSize,
		RecommendedDelay:     delay,
		Summary: fmt.Sprintf(
			"Risk %.0f%% (%s) — recommended batch size: %d, delay: %s",
			totalScore*100, level, batchSize, delay),
	}
}

// ============================================================================
// Risk Signal Functions
// ============================================================================

// sccPrivilegeGap returns a 0.0–1.0 score based on the privilege distance
// between source and target SCCs. Larger gaps = higher risk.
func sccPrivilegeGap(source, target string) float64 {
	// Privilege ranking: privileged(4) > anyuid(3) > nonroot(2) > restricted(1)
	rank := map[string]int{
		"privileged": 4,
		"anyuid":     3,
		"nonroot":    2,
		"restricted": 1,
	}

	srcRank, srcOK := rank[source]
	tgtRank, tgtOK := rank[target]

	if !srcOK || !tgtOK {
		return 0.5 // Unknown SCCs — moderate risk
	}

	// Absolute difference normalised to [0, 1]
	delta := math.Abs(float64(srcRank - tgtRank))
	return delta / 3.0 // Max delta is 3 (privileged → restricted)
}

// normaliseWorkloadCount maps workload count to a 0.0–1.0 risk score.
// Uses a logarithmic scale so 1 workload ≈ 0, 100+ ≈ 1.
func normaliseWorkloadCount(count int) float64 {
	if count <= 0 {
		return 0
	}
	// log2(count) / log2(100) ≈ logarithmic normalisation
	return math.Min(math.Log2(float64(count))/math.Log2(100), 1.0)
}

// namespaceCriticality scores how critical the targeted namespaces are.
// System namespaces (kube-system, openshift-*, istio-system) score 1.0.
func namespaceCriticality(namespaces []string) float64 {
	criticalPrefixes := []string{"kube-", "openshift-", "istio-"}
	criticalExact := map[string]bool{
		"kube-system":  true,
		"istio-system": true,
		"default":      true,
	}

	maxScore := 0.0
	for _, ns := range namespaces {
		if criticalExact[ns] {
			maxScore = 1.0
			break
		}
		for _, prefix := range criticalPrefixes {
			if len(ns) >= len(prefix) && ns[:len(prefix)] == prefix {
				maxScore = math.Max(maxScore, 0.8)
			}
		}
	}
	return maxScore
}

// timeOfDayRisk returns a lower score during off-peak hours (UTC 00–06),
// moderate during business hours (09–17), and higher during peak (17–23).
func timeOfDayRisk() float64 {
	hour := time.Now().UTC().Hour()
	switch {
	case hour >= 0 && hour < 6:
		return 0.2 // Off-peak: safest window
	case hour >= 6 && hour < 9:
		return 0.4 // Early morning
	case hour >= 9 && hour < 17:
		return 0.6 // Business hours
	default:
		return 0.8 // Peak / late evening
	}
}

// classifyRisk maps a 0.0–1.0 score to a discrete RiskLevel.
func classifyRisk(score float64) RiskLevel {
	switch {
	case score < 0.25:
		return RiskLow
	case score < 0.50:
		return RiskMedium
	case score < 0.75:
		return RiskHigh
	default:
		return RiskCritical
	}
}

// recommendRolloutParams suggests batch size and delay based on risk score.
// Low risk → large batches, short delays.
// High risk → small batches, long delays (more conservative).
func recommendRolloutParams(riskScore float64, totalWorkloads int) (batchSize int, delay time.Duration) {
	if totalWorkloads <= 0 {
		return 1, 30 * time.Second
	}

	switch {
	case riskScore < 0.25:
		// Low risk — aggressive rollout
		batchSize = totalWorkloads // All at once
		delay = 10 * time.Second
	case riskScore < 0.50:
		// Medium risk — half at a time
		batchSize = int(math.Ceil(float64(totalWorkloads) / 2))
		delay = 30 * time.Second
	case riskScore < 0.75:
		// High risk — one-third at a time
		batchSize = int(math.Ceil(float64(totalWorkloads) / 3))
		delay = 60 * time.Second
	default:
		// Critical risk — one at a time (canary-style)
		batchSize = 1
		delay = 120 * time.Second
	}

	// Ensure batch size is at least 1
	if batchSize < 1 {
		batchSize = 1
	}

	return batchSize, delay
}

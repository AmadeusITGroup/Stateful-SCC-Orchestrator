package governance

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// ============================================================================
// DefaultConfig
// ============================================================================

func TestDefaultConfig(t *testing.T) {
	cfg := DefaultConfig()

	if cfg.BaseURL == "" {
		t.Error("BaseURL should not be empty")
	}
	if cfg.Timeout != 10*time.Second {
		t.Errorf("Timeout = %v, want 10s", cfg.Timeout)
	}
	if cfg.MaxRetries != 3 {
		t.Errorf("MaxRetries = %d, want 3", cfg.MaxRetries)
	}
	if cfg.RetryDelay != 1*time.Second {
		t.Errorf("RetryDelay = %v, want 1s", cfg.RetryDelay)
	}
}

// ============================================================================
// NewClient
// ============================================================================

func TestNewClient(t *testing.T) {
	cfg := DefaultConfig()
	client := NewClient(cfg)

	if client == nil {
		t.Fatal("NewClient returned nil")
	}
	if client.config.BaseURL != cfg.BaseURL {
		t.Errorf("BaseURL = %q, want %q", client.config.BaseURL, cfg.BaseURL)
	}
}

// ============================================================================
// ValidateMigration
// ============================================================================

func TestValidateMigration_Approved(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/validate" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Method != http.MethodPost {
			t.Errorf("unexpected method: %s", r.Method)
		}
		if r.Header.Get("Content-Type") != "application/json" {
			t.Errorf("unexpected Content-Type: %s", r.Header.Get("Content-Type"))
		}

		// Decode and verify request body
		var req ValidationRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Errorf("failed to decode request: %v", err)
		}
		if req.SourceSCC != "anyuid" {
			t.Errorf("SourceSCC = %q, want %q", req.SourceSCC, "anyuid")
		}

		resp := ValidationResponse{
			Approved:  true,
			RiskLevel: "low",
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewClient(ClientConfig{
		BaseURL:    server.URL,
		Timeout:    5 * time.Second,
		MaxRetries: 0,
		RetryDelay: 100 * time.Millisecond,
	})

	resp, err := client.ValidateMigration(context.Background(), &ValidationRequest{
		PlanName:   "test-plan",
		Namespace:  "default",
		SourceSCC:  "anyuid",
		TargetSCC:  "restricted",
		Namespaces: []string{"default"},
	})

	if err != nil {
		t.Fatalf("ValidateMigration failed: %v", err)
	}
	if !resp.Approved {
		t.Error("expected Approved=true")
	}
	if resp.RiskLevel != "low" {
		t.Errorf("RiskLevel = %q, want %q", resp.RiskLevel, "low")
	}
}

func TestValidateMigration_Denied(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := ValidationResponse{
			Approved:   false,
			Violations: []string{"Privilege escalation blocked"},
			RiskLevel:  "high",
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewClient(ClientConfig{
		BaseURL:    server.URL,
		Timeout:    5 * time.Second,
		MaxRetries: 0,
		RetryDelay: 100 * time.Millisecond,
	})

	resp, err := client.ValidateMigration(context.Background(), &ValidationRequest{
		SourceSCC: "restricted",
		TargetSCC: "privileged",
	})

	if err != nil {
		t.Fatalf("ValidateMigration failed: %v", err)
	}
	if resp.Approved {
		t.Error("expected Approved=false")
	}
	if len(resp.Violations) != 1 {
		t.Errorf("len(Violations) = %d, want 1", len(resp.Violations))
	}
}

// ============================================================================
// CheckAdmission
// ============================================================================

func TestCheckAdmission_AllowMutate(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/admission/check" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}

		resp := AdmissionCheckResponse{
			Allow:     true,
			MutateSCC: "restricted",
			Reason:    "Active migration for namespace",
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewClient(ClientConfig{
		BaseURL:    server.URL,
		Timeout:    5 * time.Second,
		MaxRetries: 0,
		RetryDelay: 100 * time.Millisecond,
	})

	resp, err := client.CheckAdmission(context.Background(), &AdmissionCheckRequest{
		PodName:    "test-pod",
		Namespace:  "default",
		CurrentSCC: "anyuid",
	})

	if err != nil {
		t.Fatalf("CheckAdmission failed: %v", err)
	}
	if !resp.Allow {
		t.Error("expected Allow=true")
	}
	if resp.MutateSCC != "restricted" {
		t.Errorf("MutateSCC = %q, want %q", resp.MutateSCC, "restricted")
	}
}

func TestCheckAdmission_Deny(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		resp := AdmissionCheckResponse{
			Allow:  false,
			Reason: "No active migration",
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewClient(ClientConfig{
		BaseURL:    server.URL,
		Timeout:    5 * time.Second,
		MaxRetries: 0,
		RetryDelay: 100 * time.Millisecond,
	})

	resp, err := client.CheckAdmission(context.Background(), &AdmissionCheckRequest{
		PodName:   "test-pod",
		Namespace: "other-ns",
	})

	if err != nil {
		t.Fatalf("CheckAdmission failed: %v", err)
	}
	if resp.Allow {
		t.Error("expected Allow=false")
	}
}

// ============================================================================
// GetPolicies
// ============================================================================

func TestGetPolicies(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/policies" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		if r.Method != http.MethodGet {
			t.Errorf("unexpected method: %s", r.Method)
		}

		policies := []PolicyRule{
			{
				ID:          "rule-001",
				Name:        "Allow privilege reduction",
				Description: "Allows migration from more privileged to less privileged SCCs",
				Enabled:     true,
			},
			{
				ID:          "rule-002",
				Name:        "Block critical namespaces",
				Description: "Prevents migrations in system namespaces",
				Enabled:     true,
			},
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(policies)
	}))
	defer server.Close()

	client := NewClient(ClientConfig{
		BaseURL:    server.URL,
		Timeout:    5 * time.Second,
		MaxRetries: 0,
		RetryDelay: 100 * time.Millisecond,
	})

	policies, err := client.GetPolicies(context.Background())
	if err != nil {
		t.Fatalf("GetPolicies failed: %v", err)
	}
	if len(policies) != 2 {
		t.Errorf("len(policies) = %d, want 2", len(policies))
	}
	if policies[0].ID != "rule-001" {
		t.Errorf("policies[0].ID = %q, want %q", policies[0].ID, "rule-001")
	}
}

// ============================================================================
// HealthCheck
// ============================================================================

func TestHealthCheck_Healthy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/healthz" {
			t.Errorf("unexpected path: %s", r.URL.Path)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":"ok"}`))
	}))
	defer server.Close()

	client := NewClient(ClientConfig{
		BaseURL:    server.URL,
		Timeout:    5 * time.Second,
		MaxRetries: 0,
		RetryDelay: 100 * time.Millisecond,
	})

	err := client.HealthCheck(context.Background())
	if err != nil {
		t.Fatalf("HealthCheck failed: %v", err)
	}
}

func TestHealthCheck_Unhealthy(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":"error"}`))
	}))
	defer server.Close()

	client := NewClient(ClientConfig{
		BaseURL:    server.URL,
		Timeout:    5 * time.Second,
		MaxRetries: 0,
		RetryDelay: 100 * time.Millisecond,
	})

	err := client.HealthCheck(context.Background())
	if err == nil {
		t.Error("expected error for unhealthy server")
	}
}

// ============================================================================
// Error Handling
// ============================================================================

func TestValidateMigration_ServerError_Retries(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		if callCount <= 2 {
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte(`{"error":"temporary"}`))
			return
		}
		resp := ValidationResponse{Approved: true}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(resp)
	}))
	defer server.Close()

	client := NewClient(ClientConfig{
		BaseURL:    server.URL,
		Timeout:    5 * time.Second,
		MaxRetries: 3,
		RetryDelay: 10 * time.Millisecond, // Fast retries for test
	})

	resp, err := client.ValidateMigration(context.Background(), &ValidationRequest{
		SourceSCC: "anyuid",
		TargetSCC: "restricted",
	})

	if err != nil {
		t.Fatalf("expected success after retries, got error: %v", err)
	}
	if !resp.Approved {
		t.Error("expected Approved=true after retry")
	}
	if callCount != 3 {
		t.Errorf("expected 3 calls (2 failures + 1 success), got %d", callCount)
	}
}

func TestValidateMigration_ClientError_NoRetry(t *testing.T) {
	callCount := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		callCount++
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"error":"bad request"}`))
	}))
	defer server.Close()

	client := NewClient(ClientConfig{
		BaseURL:    server.URL,
		Timeout:    5 * time.Second,
		MaxRetries: 3,
		RetryDelay: 10 * time.Millisecond,
	})

	_, err := client.ValidateMigration(context.Background(), &ValidationRequest{})
	if err == nil {
		t.Error("expected error for 400 response")
	}
	if callCount != 1 {
		t.Errorf("client errors should not retry, got %d calls", callCount)
	}
}

func TestValidateMigration_ContextCancelled(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Second)
	}))
	defer server.Close()

	client := NewClient(ClientConfig{
		BaseURL:    server.URL,
		Timeout:    100 * time.Millisecond,
		MaxRetries: 0,
		RetryDelay: 10 * time.Millisecond,
	})

	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	_, err := client.ValidateMigration(ctx, &ValidationRequest{})
	if err == nil {
		t.Error("expected error for cancelled context")
	}
}

// ============================================================================
// Types — Struct Fields
// ============================================================================

func TestValidationRequest_Fields(t *testing.T) {
	req := ValidationRequest{
		PlanName:   "test-plan",
		Namespace:  "scc-system",
		SourceSCC:  "anyuid",
		TargetSCC:  "restricted",
		Namespaces: []string{"ns-a", "ns-b"},
	}

	if req.PlanName != "test-plan" {
		t.Errorf("PlanName = %q, want %q", req.PlanName, "test-plan")
	}
	if len(req.Namespaces) != 2 {
		t.Errorf("len(Namespaces) = %d, want 2", len(req.Namespaces))
	}
}

func TestAdmissionCheckRequest_FullContext(t *testing.T) {
	req := AdmissionCheckRequest{
		PodName:         "my-pod",
		Namespace:       "production",
		CurrentSCC:      "anyuid",
		ServiceAccount:  "my-sa",
		DeploymentPhase: "canary",
		Labels:          map[string]string{"app": "web"},
		TelemetrySignals: map[string]string{
			"scc.poc/cpu-utilisation-tier": "high",
		},
	}

	if req.ServiceAccount != "my-sa" {
		t.Errorf("ServiceAccount = %q, want %q", req.ServiceAccount, "my-sa")
	}
	if len(req.TelemetrySignals) != 1 {
		t.Errorf("len(TelemetrySignals) = %d, want 1", len(req.TelemetrySignals))
	}
}

func TestPolicyRule_Fields(t *testing.T) {
	rule := PolicyRule{
		ID:                 "rule-001",
		Name:               "Test Rule",
		Description:        "A test rule",
		Enabled:            true,
		AllowedTransitions: []string{"anyuid→restricted"},
		BlockedNamespaces:  []string{"kube-system"},
	}

	if rule.ID != "rule-001" {
		t.Errorf("ID = %q, want %q", rule.ID, "rule-001")
	}
	if !rule.Enabled {
		t.Error("Enabled should be true")
	}
	if len(rule.AllowedTransitions) != 1 {
		t.Errorf("len(AllowedTransitions) = %d, want 1", len(rule.AllowedTransitions))
	}
}

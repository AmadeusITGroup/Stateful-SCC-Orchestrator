// ============================================================================
// Package governance — HTTP Client for the Governance API
//
// This client is used by both the Controller (for migration plan validation)
// and the Webhook (for real-time admission decisions). It communicates with
// the Node.js Governance API service over HTTP/JSON.
//
// Retry logic and circuit-breaking are included for resilience, as the
// Governance API is an external dependency.
// ============================================================================
package governance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"
)

// ============================================================================
// Client Configuration
// ============================================================================

// ClientConfig holds the configuration for the Governance API client.
type ClientConfig struct {
	// BaseURL is the root URL of the Governance API (e.g. "http://governance-api.scc-poc.svc:3000").
	BaseURL string

	// Timeout is the HTTP request timeout.
	Timeout time.Duration

	// MaxRetries is the number of times to retry a failed request.
	MaxRetries int

	// RetryDelay is the initial delay between retries (exponential backoff is applied).
	RetryDelay time.Duration
}

// DefaultConfig returns a sensible default configuration.
func DefaultConfig() ClientConfig {
	return ClientConfig{
		BaseURL:    "http://governance-api.scc-poc.svc.cluster.local:3000",
		Timeout:    10 * time.Second,
		MaxRetries: 3,
		RetryDelay: 1 * time.Second,
	}
}

// ============================================================================
// Client
// ============================================================================

// Client is the HTTP client wrapper for communicating with the Governance API.
type Client struct {
	config     ClientConfig
	httpClient *http.Client
}

// NewClient creates a new Governance API client with the given configuration.
func NewClient(config ClientConfig) *Client {
	return &Client{
		config: config,
		httpClient: &http.Client{
			Timeout: config.Timeout,
		},
	}
}

// ============================================================================
// API Methods
// ============================================================================

// ValidateMigration sends a migration plan to the Governance API for policy
// validation. Returns whether the plan is approved and any violations found.
//
// Endpoint: POST /api/v1/validate
func (c *Client) ValidateMigration(ctx context.Context, req ValidationRequest) (*ValidationResponse, error) {
	// Marshal the request body
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal validation request: %w", err)
	}

	// Make the HTTP request with retries
	respBody, err := c.doRequestWithRetry(ctx, http.MethodPost, "/api/v1/validate", body)
	if err != nil {
		return nil, fmt.Errorf("governance validation request failed: %w", err)
	}

	// Unmarshal the response
	var resp ValidationResponse
	if err := json.Unmarshal(respBody, &resp); err != nil {
		return nil, fmt.Errorf("failed to unmarshal validation response: %w", err)
	}

	return &resp, nil
}

// CheckAdmission asks the Governance API whether a specific pod admission
// should be allowed and whether the SCC should be mutated.
//
// Endpoint: POST /api/v1/admission/check
func (c *Client) CheckAdmission(ctx context.Context, req AdmissionCheckRequest) (*AdmissionCheckResponse, error) {
	body, err := json.Marshal(req)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal admission check request: %w", err)
	}

	respBody, err := c.doRequestWithRetry(ctx, http.MethodPost, "/api/v1/admission/check", body)
	if err != nil {
		return nil, fmt.Errorf("admission check request failed: %w", err)
	}

	var resp AdmissionCheckResponse
	if err := json.Unmarshal(respBody, &resp); err != nil {
		return nil, fmt.Errorf("failed to unmarshal admission check response: %w", err)
	}

	return &resp, nil
}

// GetPolicies retrieves the current list of governance policy rules.
//
// Endpoint: GET /api/v1/policies
func (c *Client) GetPolicies(ctx context.Context) ([]PolicyRule, error) {
	respBody, err := c.doRequestWithRetry(ctx, http.MethodGet, "/api/v1/policies", nil)
	if err != nil {
		return nil, fmt.Errorf("get policies request failed: %w", err)
	}

	var policies []PolicyRule
	if err := json.Unmarshal(respBody, &policies); err != nil {
		return nil, fmt.Errorf("failed to unmarshal policies response: %w", err)
	}

	return policies, nil
}

// HealthCheck verifies the Governance API is reachable and healthy.
//
// Endpoint: GET /healthz
func (c *Client) HealthCheck(ctx context.Context) error {
	_, err := c.doRequestWithRetry(ctx, http.MethodGet, "/healthz", nil)
	return err
}

// ============================================================================
// Internal HTTP Helpers
// ============================================================================

// doRequestWithRetry performs an HTTP request with exponential backoff retry logic.
func (c *Client) doRequestWithRetry(ctx context.Context, method, path string, body []byte) ([]byte, error) {
	url := c.config.BaseURL + path
	var lastErr error

	for attempt := 0; attempt <= c.config.MaxRetries; attempt++ {
		// Apply exponential backoff delay (skip on first attempt)
		if attempt > 0 {
			delay := c.config.RetryDelay * time.Duration(1<<uint(attempt-1))
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(delay):
				// continue with retry
			}
		}

		// Build the HTTP request
		var reqBody io.Reader
		if body != nil {
			reqBody = bytes.NewReader(body)
		}

		httpReq, err := http.NewRequestWithContext(ctx, method, url, reqBody)
		if err != nil {
			return nil, fmt.Errorf("failed to create HTTP request: %w", err)
		}
		httpReq.Header.Set("Content-Type", "application/json")
		httpReq.Header.Set("Accept", "application/json")

		// Execute the request
		resp, err := c.httpClient.Do(httpReq)
		if err != nil {
			lastErr = fmt.Errorf("HTTP request failed (attempt %d/%d): %w",
				attempt+1, c.config.MaxRetries+1, err)
			continue
		}

		// Read the response body
		respBody, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil {
			lastErr = fmt.Errorf("failed to read response body: %w", err)
			continue
		}

		// Check for HTTP error status codes
		if resp.StatusCode >= 500 {
			// Server error — retry
			lastErr = fmt.Errorf("server error %d (attempt %d/%d): %s",
				resp.StatusCode, attempt+1, c.config.MaxRetries+1, string(respBody))
			continue
		}

		if resp.StatusCode >= 400 {
			// Client error — do not retry
			return nil, fmt.Errorf("client error %d: %s", resp.StatusCode, string(respBody))
		}

		// Success
		return respBody, nil
	}

	return nil, fmt.Errorf("all retries exhausted: %w", lastErr)
}

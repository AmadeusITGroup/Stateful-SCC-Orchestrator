// ============================================================================
// SCC Admission Webhook — Main Entrypoint
//
// This binary runs an HTTPS server that implements a Kubernetes Mutating
// Admission Webhook. It intercepts Pod creation requests and dynamically
// mutates the SCC annotation when an active migration is in progress.
//
// The webhook:
//  1. Loads TLS certificates for HTTPS (required by Kubernetes).
//  2. Creates a Governance API client for policy evaluation.
//  3. Registers the /mutate-pods endpoint.
//  4. Registers a /healthz endpoint for liveness/readiness probes.
//  5. Starts the HTTPS server.
//
// Configuration is via environment variables:
//   - GOVERNANCE_API_URL : URL of the Governance API
//   - TLS_CERT_FILE      : Path to the TLS certificate (default: /certs/tls.crt)
//   - TLS_KEY_FILE       : Path to the TLS private key (default: /certs/tls.key)
//   - LISTEN_PORT        : Port to listen on (default: 8443)
//
// ============================================================================
package main

import (
	"crypto/tls"
	"fmt"
	"net/http"
	"os"
	"time"

	"sigs.k8s.io/controller-runtime/pkg/log"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"

	governance "github.com/scc-orchestration/scc-poc/pkg/governance"
	webhook "github.com/scc-orchestration/scc-poc/pkg/webhook"
)

func main() {
	// -----------------------------------------------------------------------
	// Configure structured logging
	// -----------------------------------------------------------------------
	opts := zap.Options{Development: true}
	log.SetLogger(zap.New(zap.UseFlagOptions(&opts)))
	logger := log.Log.WithName("webhook-main")

	logger.Info("Starting SCC Admission Webhook")

	// -----------------------------------------------------------------------
	// Read configuration from environment variables
	// -----------------------------------------------------------------------
	governanceURL := envOrDefault("GOVERNANCE_API_URL", "http://governance-api.scc-poc.svc.cluster.local:3000")
	certFile := envOrDefault("TLS_CERT_FILE", "/certs/tls.crt")
	keyFile := envOrDefault("TLS_KEY_FILE", "/certs/tls.key")
	port := envOrDefault("LISTEN_PORT", "8443")

	logger.Info("Configuration loaded",
		"governanceURL", governanceURL,
		"certFile", certFile,
		"keyFile", keyFile,
		"port", port)

	// -----------------------------------------------------------------------
	// Create the Governance API client
	// -----------------------------------------------------------------------
	govConfig := governance.DefaultConfig()
	govConfig.BaseURL = governanceURL
	govClient := governance.NewClient(govConfig)

	// -----------------------------------------------------------------------
	// Create the admission handler
	// -----------------------------------------------------------------------
	handler := webhook.NewAdmissionHandler(govClient)

	// -----------------------------------------------------------------------
	// Set up HTTP routes
	// -----------------------------------------------------------------------
	mux := http.NewServeMux()

	// Main webhook endpoint — receives AdmissionReview requests from the API server
	mux.Handle(webhook.Path(), handler)

	// Per-pod mutation log endpoint (Patent: "per-pod enforcement")
	// Returns a queryable log of every SCC mutation decision per pod.
	// Example: GET /api/v1/pod-mutations?namespace=my-app&status=Mutated&limit=50
	mux.Handle(webhook.PodMutationLogPath(), &webhook.PodMutationLogHandler{})

	// Health check endpoint — used by Kubernetes liveness/readiness probes
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	// Readiness endpoint — could check governance API connectivity
	mux.HandleFunc("/readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := govClient.HealthCheck(r.Context()); err != nil {
			logger.Error(err, "Governance API health check failed")
			http.Error(w, "governance api unreachable", http.StatusServiceUnavailable)
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte("ok"))
	})

	// -----------------------------------------------------------------------
	// Load TLS certificates
	// -----------------------------------------------------------------------
	cert, err := tls.LoadX509KeyPair(certFile, keyFile)
	if err != nil {
		logger.Error(err, "Failed to load TLS certificates",
			"certFile", certFile, "keyFile", keyFile)
		os.Exit(1)
	}

	// -----------------------------------------------------------------------
	// Configure and start the HTTPS server
	// -----------------------------------------------------------------------
	server := &http.Server{
		Addr:              fmt.Sprintf(":%s", port),
		Handler:           mux,
		ReadHeaderTimeout: 10 * time.Second,
		TLSConfig: &tls.Config{
			Certificates: []tls.Certificate{cert},
			MinVersion:   tls.VersionTLS12, // Enforce minimum TLS 1.2
		},
	}

	logger.Info("Webhook server listening", "addr", server.Addr)

	if err := server.ListenAndServeTLS("", ""); err != nil {
		logger.Error(err, "Webhook server failed")
		os.Exit(1)
	}
}

// envOrDefault reads an environment variable and returns a default if not set.
func envOrDefault(key, defaultVal string) string {
	if val, ok := os.LookupEnv(key); ok && val != "" {
		return val
	}
	return defaultVal
}

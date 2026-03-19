// ============================================================================
// SCC Migration Controller — Main Entrypoint
//
// This binary bootstraps a Kubernetes controller manager using the
// controller-runtime library. It:
//
//  1. Registers the SCCMigrationPlan CRD types with the API scheme.
//  2. Creates a controller manager connected to the cluster.
//  3. Instantiates the SCCMigrationPlan reconciler with a governance client.
//  4. Starts the manager, which begins watching for CR events.
//
// Configuration is via environment variables:
//   - GOVERNANCE_API_URL  : URL of the Governance API (default: http://governance-api.scc-poc.svc:3000)
//   - REQUEUE_INTERVAL    : Seconds between reconciliation passes (default: 30)
//   - METRICS_BIND_ADDR   : Address for the Prometheus metrics endpoint (default: :8080)
//   - HEALTH_PROBE_ADDR   : Address for the health probe endpoint (default: :8081)
//
// ============================================================================
package main

import (
	"os"
	"strconv"
	"time"

	"k8s.io/apimachinery/pkg/runtime"
	utilruntime "k8s.io/apimachinery/pkg/util/runtime"
	clientgoscheme "k8s.io/client-go/kubernetes/scheme"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/healthz"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricsserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	v1 "github.com/scc-orchestration/scc-poc/pkg/api/v1"
	controller "github.com/scc-orchestration/scc-poc/pkg/controller"
	governance "github.com/scc-orchestration/scc-poc/pkg/governance"
)

// scheme registers all known API types so the controller-runtime can
// serialise/deserialise them automatically.
var scheme = runtime.NewScheme()

func init() {
	// Register the core Kubernetes types (Pod, Deployment, etc.)
	utilruntime.Must(clientgoscheme.AddToScheme(scheme))

	// Register our custom SCCMigrationPlan types
	utilruntime.Must(v1.AddToScheme(scheme))
}

func main() {
	// -----------------------------------------------------------------------
	// Configure structured logging
	// -----------------------------------------------------------------------
	opts := zap.Options{Development: true}
	ctrl.SetLogger(zap.New(zap.UseFlagOptions(&opts)))

	logger := ctrl.Log.WithName("setup")
	logger.Info("Starting SCC Migration Controller")

	// -----------------------------------------------------------------------
	// Read configuration from environment variables
	// -----------------------------------------------------------------------
	metricsAddr := envOrDefault("METRICS_BIND_ADDR", ":8080")
	probeAddr := envOrDefault("HEALTH_PROBE_ADDR", ":8081")
	governanceURL := envOrDefault("GOVERNANCE_API_URL", "http://governance-api.scc-poc.svc.cluster.local:3000")
	requeueSec, _ := strconv.Atoi(envOrDefault("REQUEUE_INTERVAL", "30"))
	requeueInterval := time.Duration(requeueSec) * time.Second

	logger.Info("Configuration loaded",
		"metricsAddr", metricsAddr,
		"probeAddr", probeAddr,
		"governanceURL", governanceURL,
		"requeueInterval", requeueInterval)

	// -----------------------------------------------------------------------
	// Create the controller manager
	// -----------------------------------------------------------------------
	mgr, err := ctrl.NewManager(ctrl.GetConfigOrDie(), ctrl.Options{
		Scheme: scheme,
		Metrics: metricsserver.Options{
			BindAddress: metricsAddr,
		},
		HealthProbeBindAddress: probeAddr,
		LeaderElection:         true,
		LeaderElectionID:       "scc-controller-leader-election",
	})
	if err != nil {
		logger.Error(err, "Unable to create controller manager")
		os.Exit(1)
	}

	// -----------------------------------------------------------------------
	// Create the Governance API client
	// -----------------------------------------------------------------------
	govConfig := governance.DefaultConfig()
	govConfig.BaseURL = governanceURL
	govClient := governance.NewClient(govConfig)

	// -----------------------------------------------------------------------
	// Register the SCCMigrationPlan reconciler
	// -----------------------------------------------------------------------
	reconciler := &controller.SCCMigrationPlanReconciler{
		Client:           mgr.GetClient(),
		Scheme:           mgr.GetScheme(),
		GovernanceClient: govClient,
		RiskEngine:       controller.NewRiskEngine(),
		RequeueInterval:  requeueInterval,
	}

	if err := reconciler.SetupWithManager(mgr); err != nil {
		logger.Error(err, "Unable to create SCCMigrationPlan controller")
		os.Exit(1)
	}

	// -----------------------------------------------------------------------
	// Register health checks
	// -----------------------------------------------------------------------
	if err := mgr.AddHealthzCheck("healthz", healthz.Ping); err != nil {
		logger.Error(err, "Unable to register healthz check")
		os.Exit(1)
	}
	if err := mgr.AddReadyzCheck("readyz", healthz.Ping); err != nil {
		logger.Error(err, "Unable to register readyz check")
		os.Exit(1)
	}

	// -----------------------------------------------------------------------
	// Start the manager (blocking call)
	// -----------------------------------------------------------------------
	logger.Info("Starting controller manager")
	if err := mgr.Start(ctrl.SetupSignalHandler()); err != nil {
		logger.Error(err, "Controller manager exited with error")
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

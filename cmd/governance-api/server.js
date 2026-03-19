// ============================================================================
// Governance API — Express.js Server
//
// This service provides a REST API for evaluating organisational governance
// policies related to SCC migrations. It is consumed by:
//
//   - The SCC Migration Controller (for plan-level validation)
//   - The Admission Webhook (for real-time pod admission decisions)
//
// Endpoints:
//   POST /api/v1/validate          — Validate a migration plan against policies
//   POST /api/v1/admission/check   — Check whether a pod's SCC should be mutated
//   GET  /api/v1/policies          — List all governance policy rules
//   GET  /api/v1/migrations/active — Get active migrations (used by webhook)
//   GET  /healthz                  — Health check
//
// Configuration:
//   PORT              — Server port (default: 3000)
//   LOG_LEVEL         — Logging level (default: info)
// ============================================================================

const express = require('express');
const morgan = require('morgan');

const app = express();
const PORT = process.env.PORT || 3000;

// ============================================================================
// Middleware
// ============================================================================

// Parse JSON request bodies
app.use(express.json());

// HTTP request logging
app.use(morgan('combined'));

// ============================================================================
// In-Memory Data Store (PoC — replace with database in production)
// ============================================================================

// Governance policy rules define what SCC migrations are allowed.
// In production these would come from a database or policy engine (e.g. OPA).
const policyRules = [
  {
    id: 'rule-001',
    name: 'Allow privilege reduction',
    description: 'Allows migration from more privileged to less privileged SCCs',
    enabled: true,
    // Permitted transitions: source → target
    allowedTransitions: [
      'privileged→anyuid',
      'privileged→restricted',
      'privileged→nonroot',
      'anyuid→restricted',
      'anyuid→nonroot',
      'nonroot→restricted',
    ],
    blockedNamespaces: [],
  },
  {
    id: 'rule-002',
    name: 'Block critical namespace migrations',
    description: 'Prevents SCC migrations in system-critical namespaces',
    enabled: true,
    allowedTransitions: [],
    blockedNamespaces: [
      'kube-system',
      'openshift-*',
      'istio-system',
    ],
  },
  {
    id: 'rule-003',
    name: 'Block privilege escalation',
    description: 'Prevents migration from less privileged to more privileged SCCs',
    enabled: true,
    // These are BLOCKED transitions (inverse of rule-001)
    allowedTransitions: [],
    blockedTransitions: [
      'restricted→anyuid',
      'restricted→privileged',
      'nonroot→anyuid',
      'nonroot→privileged',
      'anyuid→privileged',
    ],
    blockedNamespaces: [],
  },
];

// Active migrations — tracks which migrations are in progress.
// The controller updates this via webhook, or this can be populated
// by watching SCCMigrationPlan CRs (in production).
const activeMigrations = new Map();

// ============================================================================
// SCC Version Registry (Patent Claim 1.1 — Dual-Layer SCC Abstraction)
//
// "A dual-layer SCC abstraction module maintaining concurrent SCC policy
// versions." This registry records every SCC version that is activated
// or deactivated across all migrations, providing a global view of which
// SCC versions are currently active and their lifecycle history.
// ============================================================================
const sccVersionRegistry = [];
const SCC_VERSION_REGISTRY_MAX = 500;

/**
 * Records an SCC version lifecycle event in the version registry.
 * @param {string} version      — The SCC policy name (e.g. "restricted")
 * @param {string} role         — "source" or "target"
 * @param {string} action       — "activated" or "deactivated"
 * @param {string} planName     — The migration plan that triggered this event
 * @param {string} namespace    — The namespace of the migration plan
 */
function recordSCCVersionEvent(version, role, action, planName, namespace) {
  const entry = {
    timestamp: new Date().toISOString(),
    version,
    role,
    action,
    planName,
    namespace,
  };
  sccVersionRegistry.push(entry);
  if (sccVersionRegistry.length > SCC_VERSION_REGISTRY_MAX) {
    sccVersionRegistry.splice(0, sccVersionRegistry.length - SCC_VERSION_REGISTRY_MAX);
  }
  console.log(`[SCC-VERSION] ${entry.timestamp} | ${version} (${role}) | ${action} | plan=${planName}`);
}

// ============================================================================
// Per-Pod Migration Log (Patent: "real-time, per-pod enforcement")
//
// Records SCC mutations at the individual pod level. The webhook pushes
// per-pod mutation events here for centralised tracking and audit.
// ============================================================================
const podMigrationLog = [];
const POD_MIGRATION_LOG_MAX = 5000;

// ============================================================================
// Audit Log (Patent Claim 4)
//
// "The isolated governance interface mediates all SCC API commands through
// an API broker proxy enforcing multi-tenant role-based access controls
// and comprehensive audit trails."
//
// In production, audit logs would be stored in an immutable, append-only
// database (e.g. Elasticsearch, Splunk, or a blockchain-backed log).
// For this PoC, we use an in-memory ring buffer.
// ============================================================================
const AUDIT_LOG_MAX = 1000;
const auditLog = [];

/**
 * Records an audit log entry for every governance API operation.
 * Captures timestamp, action, actor (from headers), details, and result.
 *
 * @param {string} action    — The governance action (e.g. "validate", "admission-check")
 * @param {object} details   — Request details
 * @param {string} result    — Outcome ("approved", "denied", "error")
 * @param {object} req       — Express request (for extracting actor info)
 */
function recordAuditLog(action, details, result, req) {
  const entry = {
    timestamp: new Date().toISOString(),
    action,
    // Extract actor from RBAC headers (set by API broker proxy in production)
    actor: req.headers['x-authenticated-user'] || req.headers['x-forwarded-for'] || 'system',
    role: req.headers['x-user-role'] || 'unknown',
    // Request source
    sourceIP: req.ip || req.connection?.remoteAddress || 'unknown',
    userAgent: req.headers['user-agent'] || 'unknown',
    // Details and result
    details,
    result,
  };

  auditLog.push(entry);

  // Ring buffer — trim oldest entries
  if (auditLog.length > AUDIT_LOG_MAX) {
    auditLog.splice(0, auditLog.length - AUDIT_LOG_MAX);
  }

  console.log(`[AUDIT] ${entry.timestamp} | ${entry.action} | actor=${entry.actor} | role=${entry.role} | result=${entry.result}`);
}

// ============================================================================
// RBAC Middleware (Patent Claim 4)
//
// "API Broker Proxy that mediates all SCC API calls between governance plane
// and live cluster, enforcing strict RBAC and authentication."
//
// In production, this would validate JWT tokens and check role-based
// permissions. For this PoC, we enforce a simple role-based check using
// headers set by the upstream API broker proxy.
// ============================================================================

/**
 * RBAC middleware that checks the X-User-Role header for the required role.
 * Returns 403 if the caller lacks the necessary permissions.
 *
 * @param {string[]} allowedRoles — Roles permitted to call this endpoint
 */
function requireRole(...allowedRoles) {
  return (req, res, next) => {
    const userRole = req.headers['x-user-role'] || 'viewer';

    // Allow 'admin' to access everything
    if (userRole === 'admin' || allowedRoles.includes(userRole)) {
      return next();
    }

    // If no role checking is enabled (dev mode), skip
    if (process.env.ENFORCE_RBAC !== 'true') {
      return next();
    }

    recordAuditLog('rbac-denied', {
      path: req.path,
      method: req.method,
      requiredRoles: allowedRoles,
      actualRole: userRole,
    }, 'denied', req);

    return res.status(403).json({
      error: 'Forbidden',
      message: `Role "${userRole}" is not permitted. Required: ${allowedRoles.join(', ')}`,
    });
  };
}

// ============================================================================
// Helper Functions
// ============================================================================

/**
 * Checks whether a namespace matches a pattern (supports trailing wildcard).
 * Example: "openshift-*" matches "openshift-monitoring", "openshift-logging", etc.
 *
 * @param {string} namespace  — The namespace to check
 * @param {string} pattern    — The pattern to match against
 * @returns {boolean}
 */
function matchesNamespacePattern(namespace, pattern) {
  if (pattern.endsWith('*')) {
    // Wildcard match: check if namespace starts with the prefix
    const prefix = pattern.slice(0, -1);
    return namespace.startsWith(prefix);
  }
  // Exact match
  return namespace === pattern;
}

/**
 * Evaluates all governance rules against a proposed migration.
 *
 * @param {string}   sourceSCC   — Current SCC (e.g. "anyuid")
 * @param {string}   targetSCC   — Desired SCC (e.g. "restricted")
 * @param {string[]} namespaces  — Affected namespaces
 * @returns {{ approved: boolean, violations: string[], riskLevel: string, recommendations: string[] }}
 */
function evaluateRules(sourceSCC, targetSCC, namespaces) {
  const violations = [];
  const recommendations = [];
  const transition = `${sourceSCC}→${targetSCC}`;

  for (const rule of policyRules) {
    if (!rule.enabled) continue;

    // Check blocked namespace rules
    if (rule.blockedNamespaces && rule.blockedNamespaces.length > 0) {
      for (const ns of namespaces) {
        for (const pattern of rule.blockedNamespaces) {
          if (matchesNamespacePattern(ns, pattern)) {
            violations.push(
              `[${rule.id}] ${rule.name}: namespace "${ns}" matches blocked pattern "${pattern}"`
            );
          }
        }
      }
    }

    // Check blocked transitions
    if (rule.blockedTransitions && rule.blockedTransitions.includes(transition)) {
      violations.push(
        `[${rule.id}] ${rule.name}: transition "${transition}" is explicitly blocked`
      );
    }

    // Check if the transition is in any rule's allowed list
    if (rule.allowedTransitions && rule.allowedTransitions.length > 0) {
      if (rule.allowedTransitions.includes(transition)) {
        recommendations.push(
          `[${rule.id}] Transition "${transition}" is explicitly approved by "${rule.name}"`
        );
      }
    }
  }

  // Determine risk level based on the SCC transition
  let riskLevel = 'low';
  if (sourceSCC === 'privileged') riskLevel = 'medium';
  if (targetSCC === 'privileged') riskLevel = 'high';

  return {
    approved: violations.length === 0,
    violations,
    riskLevel,
    recommendations,
  };
}

// ============================================================================
// API Routes
// ============================================================================

// ---------------------------------------------------------------------------
// POST /api/v1/validate — Validate a migration plan
// ---------------------------------------------------------------------------
// Called by the SCC Migration Controller during the Validating phase.
// Evaluates the migration against all governance rules.
app.post('/api/v1/validate', requireRole('admin', 'operator'), (req, res) => {
  const { planName, namespace, sourceSCC, targetSCC, namespaces } = req.body;

  console.log(`[VALIDATE] Plan: ${planName}, ${sourceSCC} → ${targetSCC}, namespaces: ${namespaces}`);

  // Input validation
  if (!sourceSCC || !targetSCC || !namespaces || namespaces.length === 0) {
    return res.status(400).json({
      approved: false,
      violations: ['Missing required fields: sourceSCC, targetSCC, namespaces'],
    });
  }

  // Evaluate governance rules
  const result = evaluateRules(sourceSCC, targetSCC, namespaces);

  console.log(`[VALIDATE] Result: approved=${result.approved}, violations=${result.violations.length}`);

  // Record audit log entry (Claim 4: comprehensive audit trails)
  recordAuditLog('validate', {
    planName, sourceSCC, targetSCC, namespaces,
  }, result.approved ? 'approved' : 'denied', req);

  res.json(result);
});

// ---------------------------------------------------------------------------
// POST /api/v1/admission/check — Real-time admission check
// ---------------------------------------------------------------------------
// Called by the Admission Webhook for each pod creation.
// Determines whether the pod's SCC should be mutated.
app.post('/api/v1/admission/check', (req, res) => {
  const { podName, namespace, currentSCC, requestedSCC, labels,
          serviceAccount, deploymentPhase, telemetrySignals } = req.body;

  console.log(`[ADMISSION] Pod: ${podName}, NS: ${namespace}, SCC: ${currentSCC}, ` +
              `SA: ${serviceAccount || 'N/A'}, Phase: ${deploymentPhase || 'N/A'}`);

  // -------------------------------------------------------------------------
  // Context-Aware SCC Selection (Patent Claim 2)
  // "The admission control webhook selects SCC policy versions without relying
  // on static namespace labels but instead uses dynamic selectors including
  // pod annotations and real-time workload telemetry."
  //
  // Use service account, deployment phase, and telemetry signals to make
  // more informed admission decisions.
  // -------------------------------------------------------------------------

  // Skip canary pods during initial deployment phase (safety measure)
  if (deploymentPhase === 'canary') {
    const result = {
      allow: true,
      mutateSCC: '',
      reason: 'Canary deployment phase — skipping SCC mutation for safety',
    };
    recordAuditLog('admission-check', {
      podName, namespace, currentSCC, serviceAccount, deploymentPhase,
    }, 'skipped-canary', req);
    return res.json(result);
  }

  // Check telemetry risk signal — block mutation if pod has high error rate
  if (telemetrySignals && telemetrySignals['scc.poc/error-rate'] === 'high') {
    const result = {
      allow: true,
      mutateSCC: '',
      reason: 'High error rate telemetry signal — deferring SCC mutation',
    };
    recordAuditLog('admission-check', {
      podName, namespace, currentSCC, telemetrySignals,
    }, 'deferred-telemetry', req);
    return res.json(result);
  }

  // Check if there is an active migration for this namespace
  let activeMigration = null;
  for (const [, migration] of activeMigrations) {
    if (migration.namespaces.includes(namespace) &&
        migration.sourceSCC === currentSCC &&
        migration.phase === 'Migrating') {
      activeMigration = migration;
      break;
    }
  }

  // No active migration — allow the pod unchanged
  if (!activeMigration) {
    const result = {
      allow: true,
      mutateSCC: '',
      reason: 'No active migration for this namespace/SCC combination',
    };
    recordAuditLog('admission-check', {
      podName, namespace, currentSCC,
    }, 'no-active-migration', req);
    return res.json(result);
  }

  // Active migration found — check if we should mutate
  // Verify the transition is governance-approved
  const ruleCheck = evaluateRules(currentSCC, activeMigration.targetSCC, [namespace]);

  if (!ruleCheck.approved) {
    const result = {
      allow: true,
      mutateSCC: '',
      reason: `Governance blocks mutation: ${ruleCheck.violations.join('; ')}`,
    };
    recordAuditLog('admission-check', {
      podName, namespace, currentSCC, targetSCC: activeMigration.targetSCC,
    }, 'blocked', req);
    return res.json(result);
  }

  // Approve the mutation
  console.log(`[ADMISSION] Approving mutation: ${currentSCC} → ${activeMigration.targetSCC}`);

  const approvedResult = {
    allow: true,
    mutateSCC: activeMigration.targetSCC,
    reason: `Active migration "${activeMigration.planName}" in progress`,
  };

  recordAuditLog('admission-check', {
    podName, namespace, currentSCC, targetSCC: activeMigration.targetSCC,
    serviceAccount, deploymentPhase,
  }, 'approved-mutation', req);

  res.json(approvedResult);
});

// ---------------------------------------------------------------------------
// GET /api/v1/policies — List all governance policy rules
// ---------------------------------------------------------------------------
app.get('/api/v1/policies', (req, res) => {
  res.json(policyRules);
});

// ---------------------------------------------------------------------------
// GET /api/v1/migrations/active — Get all active migrations
// ---------------------------------------------------------------------------
app.get('/api/v1/migrations/active', (req, res) => {
  const migrations = Array.from(activeMigrations.values());
  res.json(migrations);
});

// ---------------------------------------------------------------------------
// POST /api/v1/migrations/active — Register/update an active migration
// ---------------------------------------------------------------------------
// Called by the controller when a migration enters the Migrating or Mirroring phase.
app.post('/api/v1/migrations/active', (req, res) => {
  const { planName, namespace, sourceSCC, targetSCC, namespaces, phase } = req.body;

  console.log(`[MIGRATION] Registering: ${planName}, phase: ${phase}`);

  if (!planName) {
    return res.status(400).json({ error: 'planName is required' });
  }

  const key = `${namespace}/${planName}`;
  const isNew = !activeMigrations.has(key);

  activeMigrations.set(key, {
    planName,
    namespace,
    sourceSCC,
    targetSCC,
    namespaces: namespaces || [],
    phase: phase || 'Migrating',
    updatedAt: new Date().toISOString(),
  });

  // Record SCC version events when a migration is first registered (Claim 1.1)
  if (isNew && sourceSCC && targetSCC) {
    recordSCCVersionEvent(sourceSCC, 'source', 'activated', planName, namespace);
    recordSCCVersionEvent(targetSCC, 'target', 'activated', planName, namespace);
  }

  recordAuditLog('migration-register', {
    planName, namespace, sourceSCC, targetSCC, phase,
  }, 'registered', req);

  res.json({ status: 'registered', key });
});

// ---------------------------------------------------------------------------
// DELETE /api/v1/migrations/active/:namespace/:name — Remove an active migration
// ---------------------------------------------------------------------------
// Called when a migration completes, fails, or is rolled back.
app.delete('/api/v1/migrations/active/:namespace/:name', (req, res) => {
  const key = `${req.params.namespace}/${req.params.name}`;

  console.log(`[MIGRATION] Removing: ${key}`);

  if (activeMigrations.has(key)) {
    const migration = activeMigrations.get(key);

    // Record SCC version deactivation events (Claim 1.1)
    if (migration.sourceSCC) {
      recordSCCVersionEvent(migration.sourceSCC, 'source', 'deactivated', migration.planName, req.params.namespace);
    }

    activeMigrations.delete(key);

    recordAuditLog('migration-remove', {
      key, planName: migration.planName,
    }, 'removed', req);

    res.json({ status: 'removed', key });
  } else {
    res.status(404).json({ error: 'Migration not found', key });
  }
});

// ---------------------------------------------------------------------------
// GET /api/v1/scc-versions — SCC Version Registry (Patent Claim 1.1)
// ---------------------------------------------------------------------------
// Returns the lifecycle history of all SCC versions across migrations.
// This implements the patent's "dual-layer SCC abstraction maintaining
// concurrent versions" by providing a complete audit trail.
//
// Supports query parameters:
//   ?version=restricted  — filter by SCC version name
//   ?action=activated    — filter by lifecycle action
//   ?limit=100           — max entries to return
app.get('/api/v1/scc-versions', (req, res) => {
  const { version, action, limit } = req.query;
  let entries = [...sccVersionRegistry];

  if (version) {
    entries = entries.filter(e => e.version === version);
  }
  if (action) {
    entries = entries.filter(e => e.action === action);
  }

  const maxEntries = parseInt(limit) || 100;
  entries = entries.slice(-maxEntries);

  // Compute currently active SCC versions (those activated but not yet deactivated)
  const activeVersions = new Set();
  for (const entry of sccVersionRegistry) {
    if (entry.action === 'activated') {
      activeVersions.add(entry.version);
    } else if (entry.action === 'deactivated') {
      activeVersions.delete(entry.version);
    }
  }

  res.json({
    total: entries.length,
    activeVersions: Array.from(activeVersions),
    entries,
  });
});

// ---------------------------------------------------------------------------
// POST /api/v1/pod-migrations — Record per-pod SCC migration (Patent)
// ---------------------------------------------------------------------------
// Called by the webhook to record individual pod SCC mutation events.
// Provides centralised per-pod migration tracking for audit purposes.
app.post('/api/v1/pod-migrations', (req, res) => {
  const { podName, namespace, fromSCC, toSCC, serviceAccount,
          deploymentPhase, status, reason } = req.body;

  if (!podName || !namespace) {
    return res.status(400).json({ error: 'podName and namespace are required' });
  }

  const entry = {
    timestamp: new Date().toISOString(),
    podName,
    namespace,
    fromSCC: fromSCC || '',
    toSCC: toSCC || '',
    serviceAccount: serviceAccount || 'default',
    deploymentPhase: deploymentPhase || 'stable',
    status: status || 'Unknown',
    reason: reason || '',
  };

  podMigrationLog.push(entry);
  if (podMigrationLog.length > POD_MIGRATION_LOG_MAX) {
    podMigrationLog.splice(0, podMigrationLog.length - POD_MIGRATION_LOG_MAX);
  }

  console.log(`[POD-MIGRATION] ${entry.podName} in ${entry.namespace}: ${entry.fromSCC} → ${entry.toSCC} (${entry.status})`);

  recordAuditLog('pod-migration', {
    podName, namespace, fromSCC, toSCC, serviceAccount, status,
  }, status, req);

  res.json({ status: 'recorded', entry });
});

// ---------------------------------------------------------------------------
// GET /api/v1/pod-migrations — Query per-pod SCC migration log (Patent)
// ---------------------------------------------------------------------------
// Returns per-pod migration records with filtering support.
// Supports: ?namespace=..., ?status=Mutated, ?fromSCC=anyuid, ?limit=100
app.get('/api/v1/pod-migrations', (req, res) => {
  const { namespace, status, fromSCC, toSCC, limit } = req.query;
  let entries = [...podMigrationLog];

  if (namespace) entries = entries.filter(e => e.namespace === namespace);
  if (status) entries = entries.filter(e => e.status === status);
  if (fromSCC) entries = entries.filter(e => e.fromSCC === fromSCC);
  if (toSCC) entries = entries.filter(e => e.toSCC === toSCC);

  const maxEntries = parseInt(limit) || 100;
  entries = entries.slice(-maxEntries);

  // Summary counts
  let mutated = 0, skipped = 0, failed = 0;
  for (const e of podMigrationLog) {
    if (e.status === 'Mutated') mutated++;
    else if (e.status === 'Skipped') skipped++;
    else if (e.status === 'Failed') failed++;
  }

  res.json({
    total: entries.length,
    summary: { totalRecords: podMigrationLog.length, mutated, skipped, failed },
    entries,
  });
});

// ---------------------------------------------------------------------------
// GET /api/v1/audit — Retrieve audit log (Patent Claim 4)
// ---------------------------------------------------------------------------
// "Comprehensive audit trails" — Returns recent audit log entries.
// Supports query parameters: ?action=validate&limit=100
app.get('/api/v1/audit', requireRole('admin', 'auditor'), (req, res) => {
  const { action, limit } = req.query;
  let entries = [...auditLog];

  // Filter by action if specified
  if (action) {
    entries = entries.filter(e => e.action === action);
  }

  // Limit results (default 100)
  const maxEntries = parseInt(limit) || 100;
  entries = entries.slice(-maxEntries);

  recordAuditLog('audit-read', {
    filterAction: action || 'all',
    limit: maxEntries,
  }, 'success', req);

  res.json({
    total: entries.length,
    entries,
  });
});

// ---------------------------------------------------------------------------
// GET /healthz — Health check endpoint
// ---------------------------------------------------------------------------
app.get('/healthz', (req, res) => {
  res.status(200).json({
    status: 'healthy',
    timestamp: new Date().toISOString(),
    policyCount: policyRules.length,
    activeMigrations: activeMigrations.size,
    auditLogSize: auditLog.length,
    sccVersionRegistrySize: sccVersionRegistry.length,
    podMigrationLogSize: podMigrationLog.length,
  });
});

// ---------------------------------------------------------------------------
// GET / — Root endpoint (API info)
// ---------------------------------------------------------------------------
app.get('/', (req, res) => {
  res.json({
    service: 'SCC Governance API',
    version: '1.0.0',
    description: 'Governance policy engine for SCC migration orchestration',
    endpoints: [
      'POST   /api/v1/validate',
      'POST   /api/v1/admission/check',
      'GET    /api/v1/policies',
      'GET    /api/v1/migrations/active',
      'POST   /api/v1/migrations/active',
      'DELETE /api/v1/migrations/active/:namespace/:name',
      'GET    /api/v1/scc-versions',
      'POST   /api/v1/pod-migrations',
      'GET    /api/v1/pod-migrations',
      'GET    /api/v1/audit',
      'GET    /healthz',
    ],
  });
});

// ============================================================================
// Start Server
// ============================================================================

// Export app for testing — only start listening when run directly
if (require.main === module) {
  app.listen(PORT, () => {
    console.log(`================================================`);
    console.log(`  SCC Governance API running on port ${PORT}`);
    console.log(`  Loaded ${policyRules.length} governance rules`);
    console.log(`================================================`);
  });
}

module.exports = app;

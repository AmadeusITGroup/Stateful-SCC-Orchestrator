// ============================================================================
// Governance API — Unit Tests
//
// Tests for the Express.js governance policy engine using Node.js built-in
// test runner (node:test) and assertion library (node:assert).
//
// Run with:  node --test server.test.js
// ============================================================================

const { describe, it, before, after, beforeEach } = require('node:test');
const assert = require('node:assert/strict');
const http = require('node:http');

const app = require('./server');

// ============================================================================
// Test Helpers
// ============================================================================

/**
 * Creates a test server on a random port and returns helpers for making
 * HTTP requests against it.
 */
function createTestServer() {
  const server = http.createServer(app);
  let baseURL;

  return {
    start() {
      return new Promise((resolve) => {
        server.listen(0, '127.0.0.1', () => {
          const { port } = server.address();
          baseURL = `http://127.0.0.1:${port}`;
          resolve();
        });
      });
    },
    stop() {
      return new Promise((resolve) => {
        server.close(resolve);
      });
    },
    /**
     * Make an HTTP request to the test server.
     * @param {string} method
     * @param {string} path
     * @param {object} [body]
     * @param {object} [headers]
     * @returns {Promise<{statusCode: number, body: any, headers: object}>}
     */
    request(method, path, body, headers = {}) {
      return new Promise((resolve, reject) => {
        const url = new URL(path, baseURL);
        const options = {
          method,
          hostname: url.hostname,
          port: url.port,
          path: url.pathname + url.search,
          headers: {
            'Content-Type': 'application/json',
            ...headers,
          },
        };

        const req = http.request(options, (res) => {
          let data = '';
          res.on('data', (chunk) => { data += chunk; });
          res.on('end', () => {
            let parsed;
            try {
              parsed = JSON.parse(data);
            } catch {
              parsed = data;
            }
            resolve({ statusCode: res.statusCode, body: parsed, headers: res.headers });
          });
        });

        req.on('error', reject);

        if (body) {
          req.write(JSON.stringify(body));
        }
        req.end();
      });
    },
  };
}

// ============================================================================
// Tests
// ============================================================================

describe('SCC Governance API', () => {
  let server;

  before(async () => {
    server = createTestServer();
    await server.start();
  });

  after(async () => {
    await server.stop();
  });

  // ==========================================================================
  // GET /healthz
  // ==========================================================================
  describe('GET /healthz', () => {
    it('should return healthy status', async () => {
      const res = await server.request('GET', '/healthz');

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.status, 'healthy');
      assert.ok(res.body.timestamp);
      assert.equal(typeof res.body.policyCount, 'number');
      assert.ok(res.body.policyCount > 0, 'should have policy rules loaded');
      assert.equal(typeof res.body.activeMigrations, 'number');
      assert.equal(typeof res.body.auditLogSize, 'number');
      assert.equal(typeof res.body.sccVersionRegistrySize, 'number');
      assert.equal(typeof res.body.podMigrationLogSize, 'number');
    });
  });

  // ==========================================================================
  // GET / — Root endpoint
  // ==========================================================================
  describe('GET /', () => {
    it('should return API info', async () => {
      const res = await server.request('GET', '/');

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.service, 'SCC Governance API');
      assert.equal(res.body.version, '1.0.0');
      assert.ok(Array.isArray(res.body.endpoints));
      assert.ok(res.body.endpoints.length > 0);
    });
  });

  // ==========================================================================
  // GET /api/v1/policies
  // ==========================================================================
  describe('GET /api/v1/policies', () => {
    it('should return all governance policy rules', async () => {
      const res = await server.request('GET', '/api/v1/policies');

      assert.equal(res.statusCode, 200);
      assert.ok(Array.isArray(res.body));
      assert.ok(res.body.length >= 3, 'should have at least 3 default rules');
    });

    it('should include privilege reduction rule', async () => {
      const res = await server.request('GET', '/api/v1/policies');

      const rule = res.body.find(r => r.id === 'rule-001');
      assert.ok(rule, 'rule-001 should exist');
      assert.equal(rule.name, 'Allow privilege reduction');
      assert.equal(rule.enabled, true);
      assert.ok(Array.isArray(rule.allowedTransitions));
      assert.ok(rule.allowedTransitions.includes('privileged→restricted'));
    });

    it('should include blocked namespace rule', async () => {
      const res = await server.request('GET', '/api/v1/policies');

      const rule = res.body.find(r => r.id === 'rule-002');
      assert.ok(rule, 'rule-002 should exist');
      assert.ok(rule.blockedNamespaces.includes('kube-system'));
      assert.ok(rule.blockedNamespaces.includes('openshift-*'));
    });

    it('should include privilege escalation block rule', async () => {
      const res = await server.request('GET', '/api/v1/policies');

      const rule = res.body.find(r => r.id === 'rule-003');
      assert.ok(rule, 'rule-003 should exist');
      assert.ok(rule.blockedTransitions.includes('restricted→privileged'));
    });
  });

  // ==========================================================================
  // POST /api/v1/validate — Plan validation
  // ==========================================================================
  describe('POST /api/v1/validate', () => {
    it('should approve valid privilege reduction migration', async () => {
      const res = await server.request('POST', '/api/v1/validate', {
        planName: 'test-plan',
        namespace: 'default',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: ['default'],
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.approved, true);
      assert.equal(res.body.violations.length, 0);
      assert.equal(typeof res.body.riskLevel, 'string');
    });

    it('should deny privilege escalation', async () => {
      const res = await server.request('POST', '/api/v1/validate', {
        planName: 'test-escalation',
        namespace: 'default',
        sourceSCC: 'restricted',
        targetSCC: 'privileged',
        namespaces: ['default'],
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.approved, false);
      assert.ok(res.body.violations.length > 0);
    });

    it('should deny migration in blocked namespace (kube-system)', async () => {
      const res = await server.request('POST', '/api/v1/validate', {
        planName: 'test-blocked-ns',
        namespace: 'kube-system',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: ['kube-system'],
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.approved, false);
      assert.ok(
        res.body.violations.some(v => v.includes('kube-system')),
        'should mention kube-system in violation'
      );
    });

    it('should deny migration in wildcard blocked namespace (openshift-*)', async () => {
      const res = await server.request('POST', '/api/v1/validate', {
        planName: 'test-openshift',
        namespace: 'openshift-monitoring',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: ['openshift-monitoring'],
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.approved, false);
      assert.ok(
        res.body.violations.some(v => v.includes('openshift-monitoring')),
        'should mention openshift-monitoring in violation'
      );
    });

    it('should return 400 when required fields are missing', async () => {
      const res = await server.request('POST', '/api/v1/validate', {
        planName: 'test-missing',
      });

      assert.equal(res.statusCode, 400);
      assert.equal(res.body.approved, false);
      assert.ok(res.body.violations.length > 0);
    });

    it('should classify risk level based on SCC transition', async () => {
      // Migration from privileged should be medium risk
      const res1 = await server.request('POST', '/api/v1/validate', {
        planName: 'test-priv',
        namespace: 'default',
        sourceSCC: 'privileged',
        targetSCC: 'restricted',
        namespaces: ['default'],
      });
      assert.equal(res1.body.riskLevel, 'medium');

      // Migration to privileged should be high risk
      const res2 = await server.request('POST', '/api/v1/validate', {
        planName: 'test-to-priv',
        namespace: 'default',
        sourceSCC: 'restricted',
        targetSCC: 'privileged',
        namespaces: ['default'],
      });
      assert.equal(res2.body.riskLevel, 'high');

      // Normal migration should be low risk
      const res3 = await server.request('POST', '/api/v1/validate', {
        planName: 'test-low',
        namespace: 'default',
        sourceSCC: 'nonroot',
        targetSCC: 'restricted',
        namespaces: ['default'],
      });
      assert.equal(res3.body.riskLevel, 'low');
    });

    it('should include recommendations for approved transitions', async () => {
      const res = await server.request('POST', '/api/v1/validate', {
        planName: 'test-recs',
        namespace: 'default',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: ['default'],
      });

      assert.ok(Array.isArray(res.body.recommendations));
      assert.ok(
        res.body.recommendations.some(r => r.includes('rule-001')),
        'should reference the allow rule'
      );
    });
  });

  // ==========================================================================
  // POST /api/v1/admission/check — Admission decisions
  // ==========================================================================
  describe('POST /api/v1/admission/check', () => {
    it('should skip mutation for canary deployment phase', async () => {
      const res = await server.request('POST', '/api/v1/admission/check', {
        podName: 'test-pod-canary',
        namespace: 'default',
        currentSCC: 'anyuid',
        deploymentPhase: 'canary',
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.allow, true);
      assert.equal(res.body.mutateSCC, '');
      assert.ok(res.body.reason.toLowerCase().includes('canary'));
    });

    it('should defer mutation when error rate is high', async () => {
      const res = await server.request('POST', '/api/v1/admission/check', {
        podName: 'test-pod-high-err',
        namespace: 'default',
        currentSCC: 'anyuid',
        telemetrySignals: { 'scc.poc/error-rate': 'high' },
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.allow, true);
      assert.equal(res.body.mutateSCC, '');
      assert.ok(res.body.reason.toLowerCase().includes('telemetry'));
    });

    it('should allow pod unchanged when no active migration exists', async () => {
      const res = await server.request('POST', '/api/v1/admission/check', {
        podName: 'test-pod-no-migration',
        namespace: 'no-migration-ns',
        currentSCC: 'anyuid',
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.allow, true);
      assert.equal(res.body.mutateSCC, '');
      assert.ok(res.body.reason.includes('No active migration'));
    });

    it('should mutate SCC when active migration exists', async () => {
      // First, register an active migration
      const regRes = await server.request('POST', '/api/v1/migrations/active', {
        planName: 'admission-test-plan',
        namespace: 'test-admission-ns',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: ['test-admission-ns'],
        phase: 'Migrating',
      });
      assert.equal(regRes.statusCode, 200);

      // Now check admission — should approve mutation
      const res = await server.request('POST', '/api/v1/admission/check', {
        podName: 'test-pod-mutate',
        namespace: 'test-admission-ns',
        currentSCC: 'anyuid',
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.allow, true);
      assert.equal(res.body.mutateSCC, 'restricted');
      assert.ok(res.body.reason.includes('admission-test-plan'));

      // Cleanup: remove migration
      await server.request('DELETE', '/api/v1/migrations/active/test-admission-ns/admission-test-plan');
    });
  });

  // ==========================================================================
  // Active Migrations CRUD
  // ==========================================================================
  describe('Active Migrations', () => {
    it('should register a new active migration', async () => {
      const res = await server.request('POST', '/api/v1/migrations/active', {
        planName: 'crud-test',
        namespace: 'crud-ns',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: ['crud-ns'],
        phase: 'Migrating',
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.status, 'registered');
      assert.equal(res.body.key, 'crud-ns/crud-test');
    });

    it('should list active migrations', async () => {
      const res = await server.request('GET', '/api/v1/migrations/active');

      assert.equal(res.statusCode, 200);
      assert.ok(Array.isArray(res.body));
      assert.ok(res.body.some(m => m.planName === 'crud-test'));
    });

    it('should delete an active migration', async () => {
      const res = await server.request('DELETE', '/api/v1/migrations/active/crud-ns/crud-test');

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.status, 'removed');
    });

    it('should return 404 when deleting non-existent migration', async () => {
      const res = await server.request('DELETE', '/api/v1/migrations/active/fake-ns/fake-plan');

      assert.equal(res.statusCode, 404);
      assert.ok(res.body.error.includes('not found'));
    });

    it('should return 400 when planName is missing', async () => {
      const res = await server.request('POST', '/api/v1/migrations/active', {
        namespace: 'test-ns',
      });

      assert.equal(res.statusCode, 400);
      assert.ok(res.body.error.includes('planName'));
    });
  });

  // ==========================================================================
  // SCC Version Registry (Patent Claim 1.1)
  // ==========================================================================
  describe('GET /api/v1/scc-versions', () => {
    it('should return SCC version registry', async () => {
      // Register a migration to trigger version events
      await server.request('POST', '/api/v1/migrations/active', {
        planName: 'version-test',
        namespace: 'ver-ns',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: ['ver-ns'],
        phase: 'Migrating',
      });

      const res = await server.request('GET', '/api/v1/scc-versions');

      assert.equal(res.statusCode, 200);
      assert.equal(typeof res.body.total, 'number');
      assert.ok(Array.isArray(res.body.activeVersions));
      assert.ok(Array.isArray(res.body.entries));

      // Cleanup
      await server.request('DELETE', '/api/v1/migrations/active/ver-ns/version-test');
    });

    it('should filter by version name', async () => {
      const res = await server.request('GET', '/api/v1/scc-versions?version=anyuid');

      assert.equal(res.statusCode, 200);
      for (const entry of res.body.entries) {
        assert.equal(entry.version, 'anyuid');
      }
    });

    it('should filter by action', async () => {
      const res = await server.request('GET', '/api/v1/scc-versions?action=activated');

      assert.equal(res.statusCode, 200);
      for (const entry of res.body.entries) {
        assert.equal(entry.action, 'activated');
      }
    });

    it('should respect limit parameter', async () => {
      const res = await server.request('GET', '/api/v1/scc-versions?limit=2');

      assert.equal(res.statusCode, 200);
      assert.ok(res.body.entries.length <= 2);
    });
  });

  // ==========================================================================
  // Per-Pod Migration Log (Patent)
  // ==========================================================================
  describe('Pod Migrations', () => {
    it('should record a per-pod migration event', async () => {
      const res = await server.request('POST', '/api/v1/pod-migrations', {
        podName: 'pod-1',
        namespace: 'test-ns',
        fromSCC: 'anyuid',
        toSCC: 'restricted',
        serviceAccount: 'default',
        deploymentPhase: 'stable',
        status: 'Mutated',
        reason: 'Active migration',
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.status, 'recorded');
      assert.equal(res.body.entry.podName, 'pod-1');
      assert.equal(res.body.entry.fromSCC, 'anyuid');
      assert.equal(res.body.entry.toSCC, 'restricted');
      assert.equal(res.body.entry.status, 'Mutated');
      assert.ok(res.body.entry.timestamp);
    });

    it('should return 400 when podName is missing', async () => {
      const res = await server.request('POST', '/api/v1/pod-migrations', {
        namespace: 'test-ns',
      });

      assert.equal(res.statusCode, 400);
      assert.ok(res.body.error.includes('podName'));
    });

    it('should return 400 when namespace is missing', async () => {
      const res = await server.request('POST', '/api/v1/pod-migrations', {
        podName: 'pod-1',
      });

      assert.equal(res.statusCode, 400);
      assert.ok(res.body.error.includes('namespace'));
    });

    it('should query pod migration log with filters', async () => {
      // Record a few more events for filtering
      await server.request('POST', '/api/v1/pod-migrations', {
        podName: 'pod-filter-1',
        namespace: 'filter-ns',
        fromSCC: 'anyuid',
        toSCC: 'restricted',
        status: 'Mutated',
      });
      await server.request('POST', '/api/v1/pod-migrations', {
        podName: 'pod-filter-2',
        namespace: 'filter-ns',
        fromSCC: 'anyuid',
        toSCC: 'restricted',
        status: 'Skipped',
      });

      // Filter by namespace
      const res1 = await server.request('GET', '/api/v1/pod-migrations?namespace=filter-ns');
      assert.equal(res1.statusCode, 200);
      assert.ok(res1.body.entries.every(e => e.namespace === 'filter-ns'));

      // Filter by status
      const res2 = await server.request('GET', '/api/v1/pod-migrations?status=Skipped');
      assert.equal(res2.statusCode, 200);
      assert.ok(res2.body.entries.every(e => e.status === 'Skipped'));
    });

    it('should include summary counts', async () => {
      const res = await server.request('GET', '/api/v1/pod-migrations');

      assert.equal(res.statusCode, 200);
      assert.ok(res.body.summary);
      assert.equal(typeof res.body.summary.totalRecords, 'number');
      assert.equal(typeof res.body.summary.mutated, 'number');
      assert.equal(typeof res.body.summary.skipped, 'number');
      assert.equal(typeof res.body.summary.failed, 'number');
    });

    it('should respect limit parameter', async () => {
      const res = await server.request('GET', '/api/v1/pod-migrations?limit=1');

      assert.equal(res.statusCode, 200);
      assert.ok(res.body.entries.length <= 1);
    });

    it('should default optional fields', async () => {
      const res = await server.request('POST', '/api/v1/pod-migrations', {
        podName: 'pod-defaults',
        namespace: 'defaults-ns',
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.entry.fromSCC, '');
      assert.equal(res.body.entry.toSCC, '');
      assert.equal(res.body.entry.serviceAccount, 'default');
      assert.equal(res.body.entry.deploymentPhase, 'stable');
      assert.equal(res.body.entry.status, 'Unknown');
      assert.equal(res.body.entry.reason, '');
    });
  });

  // ==========================================================================
  // GET /api/v1/audit — Audit Log (Patent Claim 4)
  // ==========================================================================
  describe('GET /api/v1/audit', () => {
    it('should return audit log entries', async () => {
      // Previous requests should have generated audit entries
      const res = await server.request('GET', '/api/v1/audit');

      assert.equal(res.statusCode, 200);
      assert.ok(Array.isArray(res.body.entries));
      assert.equal(typeof res.body.total, 'number');
      assert.ok(res.body.total > 0, 'should have audit entries from previous tests');
    });

    it('should filter audit log by action', async () => {
      const res = await server.request('GET', '/api/v1/audit?action=validate');

      assert.equal(res.statusCode, 200);
      for (const entry of res.body.entries) {
        assert.equal(entry.action, 'validate');
      }
    });

    it('should respect limit parameter', async () => {
      const res = await server.request('GET', '/api/v1/audit?limit=2');

      assert.equal(res.statusCode, 200);
      assert.ok(res.body.entries.length <= 2);
    });

    it('should include actor and role from headers', async () => {
      // Make a request with RBAC headers, then check audit
      await server.request('POST', '/api/v1/validate', {
        planName: 'audit-actor-test',
        namespace: 'default',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: ['default'],
      }, {
        'x-authenticated-user': 'test-user',
        'x-user-role': 'operator',
      });

      const res = await server.request('GET', '/api/v1/audit?action=validate&limit=1');

      assert.equal(res.statusCode, 200);
      const latestEntry = res.body.entries[res.body.entries.length - 1];
      assert.equal(latestEntry.actor, 'test-user');
      assert.equal(latestEntry.role, 'operator');
    });
  });

  // ==========================================================================
  // RBAC Middleware
  // ==========================================================================
  describe('RBAC Middleware', () => {
    it('should allow admin role on protected endpoints', async () => {
      const res = await server.request('POST', '/api/v1/validate', {
        planName: 'rbac-test',
        namespace: 'default',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: ['default'],
      }, {
        'x-user-role': 'admin',
      });

      assert.equal(res.statusCode, 200);
    });

    it('should allow operator role on validate endpoint', async () => {
      const res = await server.request('POST', '/api/v1/validate', {
        planName: 'rbac-operator-test',
        namespace: 'default',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: ['default'],
      }, {
        'x-user-role': 'operator',
      });

      assert.equal(res.statusCode, 200);
    });

    it('should allow auditor role on audit endpoint', async () => {
      const res = await server.request('GET', '/api/v1/audit', null, {
        'x-user-role': 'auditor',
      });

      assert.equal(res.statusCode, 200);
    });
  });

  // ==========================================================================
  // Governance Rule Evaluation — Edge Cases
  // ==========================================================================
  describe('Rule Evaluation Edge Cases', () => {
    it('should handle multiple namespaces with mixed results', async () => {
      const res = await server.request('POST', '/api/v1/validate', {
        planName: 'multi-ns-test',
        namespace: 'default',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: ['default', 'kube-system'],
      });

      assert.equal(res.statusCode, 200);
      assert.equal(res.body.approved, false);
      assert.ok(
        res.body.violations.some(v => v.includes('kube-system')),
        'should flag kube-system even among safe namespaces'
      );
    });

    it('should handle empty namespaces array', async () => {
      const res = await server.request('POST', '/api/v1/validate', {
        planName: 'empty-ns',
        namespace: 'default',
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: [],
      });

      assert.equal(res.statusCode, 400);
    });

    it('should handle unknown SCC names gracefully', async () => {
      const res = await server.request('POST', '/api/v1/validate', {
        planName: 'unknown-scc',
        namespace: 'default',
        sourceSCC: 'custom-scc',
        targetSCC: 'another-custom',
        namespaces: ['default'],
      });

      assert.equal(res.statusCode, 200);
      // Unknown SCCs are not in any rule — should be approved (no violations)
      assert.equal(res.body.approved, true);
      assert.equal(res.body.riskLevel, 'low');
    });
  });

  // ==========================================================================
  // Integration: Full Migration Lifecycle
  // ==========================================================================
  describe('Full Migration Lifecycle', () => {
    it('should support validate → register → admission → cleanup flow', async () => {
      const planName = 'lifecycle-test';
      const ns = 'lifecycle-ns';

      // Step 1: Validate the migration plan
      const validateRes = await server.request('POST', '/api/v1/validate', {
        planName,
        namespace: ns,
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: [ns],
      });
      assert.equal(validateRes.body.approved, true, 'migration should be approved');

      // Step 2: Register the migration as active
      const regRes = await server.request('POST', '/api/v1/migrations/active', {
        planName,
        namespace: ns,
        sourceSCC: 'anyuid',
        targetSCC: 'restricted',
        namespaces: [ns],
        phase: 'Migrating',
      });
      assert.equal(regRes.body.status, 'registered');

      // Step 3: Check admission — should approve SCC mutation
      const admRes = await server.request('POST', '/api/v1/admission/check', {
        podName: 'lifecycle-pod',
        namespace: ns,
        currentSCC: 'anyuid',
      });
      assert.equal(admRes.body.allow, true);
      assert.equal(admRes.body.mutateSCC, 'restricted');

      // Step 4: Record per-pod migration
      const podRes = await server.request('POST', '/api/v1/pod-migrations', {
        podName: 'lifecycle-pod',
        namespace: ns,
        fromSCC: 'anyuid',
        toSCC: 'restricted',
        status: 'Mutated',
      });
      assert.equal(podRes.body.status, 'recorded');

      // Step 5: Verify SCC version events were created
      const verRes = await server.request('GET', '/api/v1/scc-versions');
      assert.ok(verRes.body.entries.length > 0);

      // Step 6: Clean up — remove migration
      const delRes = await server.request('DELETE', `/api/v1/migrations/active/${ns}/${planName}`);
      assert.equal(delRes.body.status, 'removed');

      // Step 7: Verify audit trail captured everything
      const auditRes = await server.request('GET', '/api/v1/audit');
      assert.ok(auditRes.body.total > 0, 'audit log should have entries');
    });
  });
});

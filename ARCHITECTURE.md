# Architecture & Component Details

In-depth technical reference for every component of the SCC Orchestration System.
For a high-level overview, see [README.md](README.md).

---

## Component Details

### 1. SCC Migration Controller (`cmd/controller/`, `pkg/controller/`)

The controller implements the **Kubernetes Operator pattern** using `controller-runtime`. It watches `SCCMigrationPlan` custom resources and drives them through a strict phase state machine.

**Key files:**
- `pkg/controller/reconciler.go` — Main reconciliation loop with phase handlers, traffic shifting, readiness gating
- `pkg/controller/phases.go` — State machine definition and transition validators (includes TrafficShifting phase)
- `pkg/controller/risk.go` — ML-based risk analytics engine with weighted scoring model (Claim 3)

**Phase State Machine:**

```mermaid
stateDiagram-v2
    direction LR

    [*] --> Pending
    Pending --> Validating

    state validating_check <<choice>>
    Validating --> validating_check
    validating_check --> Failed : Risk too high
    validating_check --> Mirroring : Validated

    state mirroring_check <<choice>>
    Mirroring --> mirroring_check
    mirroring_check --> Mirroring_Rollback : Error
    mirroring_check --> TrafficShifting : Mirror OK

    state shifting_check <<choice>>
    TrafficShifting --> shifting_check
    shifting_check --> Shifting_Rollback : Error
    shifting_check --> Migrating : 100% shifted

    state migrating_check <<choice>>
    Migrating --> migrating_check
    migrating_check --> Migrating_Rollback : Error
    migrating_check --> Completed : Success

    Completed --> [*]

    Mirroring_Rollback --> Failed
    Shifting_Rollback --> Failed
    Migrating_Rollback --> Failed
    Failed --> [*]

    classDef happy fill:#c8e6c9,stroke:#2e7d32,color:#1b5e20
    classDef danger fill:#ffcdd2,stroke:#c62828,color:#b71c1c
    classDef rollback fill:#fff3e0,stroke:#e65100,color:#bf360c
    classDef active fill:#bbdefb,stroke:#1565c0,color:#0d47a1

    class Pending active
    class Validating,Mirroring,TrafficShifting,Migrating happy
    class Completed happy
    class Failed danger
    class Mirroring_Rollback,Shifting_Rollback,Migrating_Rollback rollback
```

**Reconciliation Loop:**
1. Fetch the `SCCMigrationPlan` CR
2. Skip if terminal phase (Completed/Failed)
3. Route to the phase-specific handler
4. **Risk Assessment** (Claim 3): During Validating, the ML-based risk engine scores the plan
5. **SCC Version Recording** (Claim 1.1): Records activation of source/target SCC versions with timestamps
6. **Traffic Mirroring** (Claim 6): Shadows traffic to v2 subset without impacting live users
7. **Incremental Traffic Shifting** (Claim 6): Gradually shifts 10→25→50→75→100% traffic
8. **Readiness Gating** (Claim 6): Checks pod readiness before each shift step
9. Handler performs work and transitions to next phase
10. **SCC Version Deactivation**: On completion, source SCC is retired; on rollback, target SCC is retired
11. Update CR status (phase, conditions, risk score, traffic shift %, sccVersionHistory, workload results)

---

### 2. Admission Webhook (`cmd/webhook/`, `pkg/webhook/`)

A **Mutating Admission Webhook** that intercepts Pod creation/update requests and dynamically mutates the `openshift.io/scc` annotation when an active migration is in progress.

**Key files:**
- `pkg/webhook/handler.go` — HTTP handler, JSON Patch builder, **Pod Spec Reconciliation Agent** (Claim 5), **Per-Pod Mutation Log**
- `pkg/webhook/decision.go` — Decision engine with **context extraction** (Claim 2: annotations, service account, deployment phase, telemetry signals)

**Decision Flow:**
1. **Extract runtime context** — SCC annotation, service account, deployment phase, telemetry signals (Patent Section 2.1.3)
2. Query Governance API for an admission decision (with full context)
3. If governance says mutate → build JSON Patch to:
   - Change SCC annotation (Claim 2)
   - **Reconcile pod security context** (Claim 5): disable privilege escalation, drop capabilities, adjust SELinux, set runAsNonRoot
4. If governance says allow → pass through unchanged
5. On error → **fail-open** (never block pod creation)
6. **Record per-pod mutation** — Every decision (Mutated/Skipped/Failed) is logged with full pod context (Patent: "per-pod enforcement")

**Per-Pod Mutation Log:**
The webhook maintains an in-memory ring buffer of every per-pod SCC mutation decision. Each entry records:
- Pod name, namespace, service account, deployment phase
- From/To SCC, mutation status, governance reason
- Telemetry signals at the time of admission

Queryable via `GET /api/v1/pod-mutations?namespace=...&status=Mutated&limit=50`

---

### 3. Governance API (`cmd/governance-api/`)

A **Node.js Express** REST API that evaluates organisational policies. It is the single source of truth for whether a migration is allowed and whether individual pods should be mutated.

**Built-in Policy Rules:**

| ID | Rule | Description |
|----|------|-------------|
| `rule-001` | Allow privilege reduction | Permits downward SCC transitions (privileged→restricted) |
| `rule-002` | Block critical namespaces | Blocks `kube-system`, `openshift-*`, `istio-system` |
| `rule-003` | Block privilege escalation | Blocks upward SCC transitions (restricted→privileged) |

**Active Migration Registry:**
The API maintains an in-memory registry of active migrations. The controller registers migrations when they enter the Migrating/Mirroring phase, and the webhook queries this registry for real-time decisions.

**Audit Logging (Patent Claim 4):**
Every governance API call is recorded in an audit log with timestamp, actor, role, action, details, and result. The audit log is queryable via `GET /api/v1/audit`.

**RBAC Middleware (Patent Claim 4):**
Role-based access control via `X-User-Role` header. Sensitive endpoints like `/validate` and `/audit` require `admin` or `operator`/`auditor` roles.

**SCC Version Registry (Patent Claim 1.1):**
The API maintains a global SCC version registry that records every activation and deactivation of SCC versions across all migrations. When a migration is registered, both source and target SCC versions are recorded as "activated". When a migration is removed, the source SCC is recorded as "deactivated". This provides a complete audit trail of SCC version lifecycle events.
- `GET /api/v1/scc-versions` — Query version history with `?version=restricted&action=activated`
- Response includes `activeVersions` (currently active SCC versions) and timestamped lifecycle events

**Per-Pod Migration Tracking (Patent: per-pod enforcement):**
The API provides centralised per-pod SCC migration tracking. The webhook pushes individual pod mutation events, and operators can query them.
- `POST /api/v1/pod-migrations` — Record a per-pod SCC mutation event
- `GET /api/v1/pod-migrations` — Query per-pod records with `?namespace=...&status=Mutated&fromSCC=anyuid`
- Response includes `summary` with total mutated/skipped/failed counts

---

### 4. ML-Based Risk Analytics Engine (`pkg/controller/risk.go`)

Implements Patent Claim 3: "machine learning models trained on cluster telemetry data to predict migration risk levels."

**Risk Signals (weighted scoring):**

| Factor | Weight | Description |
|--------|--------|-------------|
| SCC privilege gap | 30% | Privilege distance between source and target SCCs |
| Workload blast radius | 20% | Number of workloads affected (logarithmic scale) |
| Namespace criticality | 20% | Whether system-critical namespaces are involved |
| Historical failure rate | 15% | Cluster-wide migration failure history |
| Time of day | 10% | Off-peak hours score lower risk |
| Governance violations | 5% | Prior policy violations |

**Output:** Risk score (0.0–1.0), risk level (Low/Medium/High/Critical), recommended batch size and delay for rollout.

---

### 5. Kubernetes Manifests (`deploy/`)

All manifests follow security best practices:
- `runAsNonRoot: true`
- `allowPrivilegeEscalation: false`
- `readOnlyRootFilesystem: true`
- `capabilities.drop: ["ALL"]`
- Resource requests/limits defined

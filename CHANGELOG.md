# Changelog

All notable changes to the SCC Orchestration System will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Added
- GitHub Packages support — container images published to ghcr.io
- Release workflow (`.github/workflows/release.yml`) for automated image publishing
- OCI image labels on all Dockerfiles
- MAINTAINERS.md and CODEOWNERS for project governance
- 7 unit test suites (6 Go + 1 Node.js) across all packages
- GitHub Actions CI pipeline with 5 jobs (Go, lint, Node.js, Docker, manifests)
- Issue templates (bug report, feature request) and PR template
- SECURITY.md with vulnerability reporting policy and SLAs
- `.golangci.yml` with 20+ linters
- Kustomization overlay for deployment manifests

### Changed
- Makefile and Kustomize image references updated to `ghcr.io/scc-orchestration/`
- Dockerfiles use wildcard COPY for lock files (`go.sum*`, `package-lock.json*`)

---

## [0.1.0] - 2026-03-12

### Added

#### Core Components
- **SCC Migration Controller** (Go) — Kubernetes operator driving `SCCMigrationPlan` CRDs through a six-phase state machine: Pending → Validating → Mirroring → TrafficShifting → Migrating → Completed
- **Admission Webhook** (Go) — Mutating webhook intercepting pod creation for dynamic SCC annotation mutation and security context reconciliation
- **Governance API** (Node.js / Express) — Isolated REST API providing policy evaluation, RBAC, audit logging, SCC version registry, and per-pod migration tracking

#### CRD & API
- `SCCMigrationPlan` Custom Resource Definition (`scc.poc/v1`) with full status subresource, phase tracking, and condition reporting
- Deep copy generators for all API types
- 13 REST API endpoints across Governance API and Admission Webhook

#### Risk Engine
- ML-based weighted risk scoring model evaluating:
  - Privilege escalation gap (source → target SCC)
  - Blast radius (affected pod count)
  - Namespace criticality classification
  - Historical failure rate
  - Time-of-day risk factor
- Configurable risk thresholds with automatic plan rejection for high-risk migrations

#### Traffic Management
- Istio VirtualService integration for shadow traffic mirroring during validation phase
- Incremental traffic weight shifting (10% → 25% → 50% → 75% → 100%) with readiness gating
- DestinationRule configuration for v1/v2 subset routing
- Automatic rollback on traffic shifting failures

#### Governance & Policy
- Isolated governance plane with independent policy evaluation
- Role-based access control (RBAC) for migration operations
- Immutable audit logging for all governance decisions
- SCC version registry with full lifecycle tracking (activation/deactivation)
- Per-pod migration state tracking

#### Deployment
- Multi-stage Docker builds using `distroless/static:nonroot` (Go) and `node:18-alpine` (Node.js)
- Kubernetes deployment manifests (namespace, RBAC, deployments, services)
- TLS certificate generation script for webhook
- Sample `SCCMigrationPlan` resources
- Self-documenting Makefile with build, test, deploy, and docker targets

#### Documentation
- README with architecture overview (Mermaid diagram), component descriptions, and project structure
- ARCHITECTURE.md — deep-dive into state machine, reconciliation loop, decision flows, and risk model
- GETTING_STARTED.md — prerequisites, build instructions, and deployment guide
- docs/API.md — complete REST API reference (13 endpoints, schemas, auth, examples)
- PATENT_CLAIMS.md — patent claim-to-source-code mapping

#### Open Source Foundation
- Apache-2.0 license
- SPDX license headers in all 12 source files
- CONTRIBUTING.md with development setup, coding standards, and PR process
- .gitignore and .dockerignore

[Unreleased]: https://github.com/scc-orchestration/scc-poc/compare/v0.1.0...HEAD
[0.1.0]: https://github.com/scc-orchestration/scc-poc/releases/tag/v0.1.0

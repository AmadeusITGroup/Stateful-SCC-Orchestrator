# Contributing to SCC Orchestration System

Thank you for your interest in contributing! This guide will help you get started.

---

## Table of Contents

- [Code of Conduct](#code-of-conduct)
- [How Can I Contribute?](#how-can-i-contribute)
- [Development Setup](#development-setup)
- [Coding Standards](#coding-standards)
- [Submitting Changes](#submitting-changes)
- [Reporting Issues](#reporting-issues)

---

## Code of Conduct

This project follows the [Contributor Covenant Code of Conduct](CODE_OF_CONDUCT.md). By participating, you are expected to uphold this code. Please report unacceptable behavior to the maintainers.

---

## How Can I Contribute?

### Reporting Bugs

- Use the [Bug Report](https://github.com/scc-orchestration/scc-poc/issues/new?template=bug_report.md) issue template
- Include steps to reproduce, expected behavior, and actual behavior
- Attach relevant logs or screenshots

### Suggesting Features

- Use the [Feature Request](https://github.com/scc-orchestration/scc-poc/issues/new?template=feature_request.md) issue template
- Describe the problem you're trying to solve and your proposed solution

### Submitting Code

- Fork the repository and create a feature branch from `main`
- Follow the coding standards below
- Write tests for new functionality
- Ensure all tests pass before submitting

---

## Development Setup

### Prerequisites

| Tool | Version | Installation |
|------|---------|-------------|
| Go | 1.21+ | [go.dev/dl](https://go.dev/dl/) |
| Node.js | 18+ | [nodejs.org](https://nodejs.org/) |
| Docker | 20+ | [docs.docker.com](https://docs.docker.com/get-docker/) |
| kubectl | 1.25+ | [kubernetes.io](https://kubernetes.io/docs/tasks/tools/) |
| golangci-lint | latest | [golangci-lint.run](https://golangci-lint.run/usage/install/) |

### Building

```bash
# Build all Go binaries
make build-all

# Build Docker images
make docker-all

# Run tests
make test

# Run linter
make lint
```

### Project Layout

| Directory | Language | Description |
|-----------|----------|-------------|
| `cmd/controller/` | Go | Controller entrypoint |
| `cmd/webhook/` | Go | Webhook entrypoint |
| `cmd/governance-api/` | Node.js | Governance API server |
| `pkg/controller/` | Go | Reconciler, risk engine, phases |
| `pkg/webhook/` | Go | Webhook handler, decision engine |
| `pkg/governance/` | Go | Governance API client |
| `pkg/api/v1/` | Go | CRD type definitions |
| `deploy/` | YAML | Kubernetes manifests |

---

## Coding Standards

### Go

- Follow [Effective Go](https://go.dev/doc/effective_go) conventions
- Use `gofmt` / `goimports` for formatting
- All exported types and functions must have GoDoc comments
- Keep functions focused — prefer small, testable units
- Handle errors explicitly; avoid `_` for error returns

### Node.js (Governance API)

- Use `const` / `let` — never `var`
- Follow existing Express.js patterns in `server.js`
- Add JSDoc comments to exported functions

### Testing

- Go tests: place in `*_test.go` files alongside source code
- JS tests: place in `*.test.js` files alongside source code
- Aim for ≥ 70% code coverage on new code
- Use table-driven tests in Go where appropriate

### Commit Messages

Follow [Conventional Commits](https://www.conventionalcommits.org/):

```
<type>(<scope>): <short description>

[optional body]

[optional footer]
```

**Types:** `feat`, `fix`, `docs`, `test`, `refactor`, `ci`, `chore`

**Examples:**
```
feat(controller): add readiness gate check before traffic shift
fix(webhook): handle nil annotations in pod spec
docs(api): add RBAC matrix to API reference
test(risk): add unit tests for privilege gap scoring
```

---

## Submitting Changes

1. **Fork** the repository and create a branch:
   ```bash
   git checkout -b feat/my-feature
   ```

2. **Make changes** following the coding standards above

3. **Write tests** for new or changed functionality

4. **Run quality checks:**
   ```bash
   make test      # Run unit tests
   make lint      # Run linter
   ```

5. **Commit** using conventional commit messages

6. **Push** to your fork and open a **Pull Request** against `main`

7. **PR checklist** — your PR should:
   - [ ] Pass all CI checks
   - [ ] Include tests for new functionality
   - [ ] Update documentation if applicable
   - [ ] Have a clear description of what changed and why

---

## Reporting Issues

- Search [existing issues](https://github.com/scc-orchestration/scc-poc/issues) before opening a new one
- Use the appropriate issue template (bug report or feature request)
- Provide as much context as possible

---

## Questions?

If you have questions about contributing, open a [Discussion](https://github.com/scc-orchestration/scc-poc/discussions) or reach out to the maintainers.

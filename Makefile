# ============================================================================
# SCC Orchestration PoC - Makefile
# ============================================================================
# Targets for building, testing, and deploying the SCC Orchestration PoC.
# ============================================================================

# --- Configuration ---
GHCR_REPO      ?= ghcr.io/scc-orchestration
IMG_CONTROLLER ?= $(GHCR_REPO)/scc-controller:latest
IMG_WEBHOOK    ?= $(GHCR_REPO)/scc-webhook:latest
IMG_GOVERNANCE ?= $(GHCR_REPO)/scc-governance-api:latest
NAMESPACE      ?= scc-poc

# --- Build Targets ---

.PHONY: build-controller
build-controller: ## Build the SCC migration controller binary
	go build -o bin/controller ./cmd/controller/

.PHONY: build-webhook
build-webhook: ## Build the admission webhook binary
	go build -o bin/webhook ./cmd/webhook/

.PHONY: build-all
build-all: build-controller build-webhook ## Build all Go binaries

# --- Docker Targets ---

.PHONY: docker-controller
docker-controller: ## Build controller Docker image
	docker build -f Dockerfile.controller -t $(IMG_CONTROLLER) .

.PHONY: docker-webhook
docker-webhook: ## Build webhook Docker image
	docker build -f Dockerfile.webhook -t $(IMG_WEBHOOK) .

.PHONY: docker-governance
docker-governance: ## Build governance API Docker image
	docker build -f cmd/governance-api/Dockerfile -t $(IMG_GOVERNANCE) ./cmd/governance-api/

.PHONY: docker-all
docker-all: docker-controller docker-webhook docker-governance ## Build all Docker images

# --- Test Targets ---

.PHONY: test
test: ## Run Go unit tests
	go test ./pkg/... -v -cover

.PHONY: lint
lint: ## Run Go linter
	golangci-lint run ./...

# --- Deployment Targets ---

.PHONY: install-crds
install-crds: ## Install CRDs into the cluster
	kubectl apply -f deploy/base/controller/crd-sccmigrationplan.yaml

.PHONY: deploy
deploy: install-crds ## Deploy all components to the cluster
	kubectl apply -f deploy/base/namespace.yaml
	kubectl apply -f deploy/base/controller/
	kubectl apply -f deploy/base/webhook/
	kubectl apply -f deploy/base/governance/
	kubectl apply -f deploy/base/traffic/istio/

.PHONY: undeploy
undeploy: ## Remove all deployed components
	kubectl delete -f deploy/base/traffic/istio/ --ignore-not-found
	kubectl delete -f deploy/base/governance/ --ignore-not-found
	kubectl delete -f deploy/base/webhook/ --ignore-not-found
	kubectl delete -f deploy/base/controller/ --ignore-not-found
	kubectl delete -f deploy/base/namespace.yaml --ignore-not-found

.PHONY: sample
sample: ## Apply the sample SCCMigrationPlan CR
	kubectl apply -f deploy/samples/sample-migrationplan.yaml

# --- Certificate Generation ---

.PHONY: generate-certs
generate-certs: ## Generate TLS certs for the webhook
	bash scripts/generate-certs.sh

# --- Help ---

.PHONY: help
help: ## Show this help message
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | \
		awk 'BEGIN {FS = ":.*?## "}; {printf "  \033[36m%-20s\033[0m %s\n", $$1, $$2}'

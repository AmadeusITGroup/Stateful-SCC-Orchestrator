# Getting Started

Step-by-step guide for building, deploying, and running the SCC Orchestration System.

---

## Prerequisites

| Tool | Version | Purpose |
|------|---------|---------|
| Kubernetes/OpenShift | 1.25+ | Target cluster |
| kubectl | 1.25+ | Cluster interaction |
| Docker | 20+ | Image building |
| Istio | 1.18+ | Traffic mirroring |
| Go | 1.21+ | Build controller/webhook |
| Node.js | 18+ | Build governance API |

---

## Step 1: Build Docker Images

```bash
# Build all three images
make docker-all

# Or individually:
make docker-controller    # scc-controller:latest
make docker-webhook       # scc-webhook:latest
make docker-governance    # governance-api:latest
```

## Step 2: Generate TLS Certificates

```bash
bash scripts/generate-certs.sh
```

This generates:
- `certs/ca.crt` — CA certificate
- `certs/tls.crt` — Webhook server cert
- `certs/tls.key` — Webhook server key
- `certs/ca-bundle.txt` — Base64 CA bundle for webhook config

## Step 3: Deploy to Cluster

```bash
# Create namespace, CRDs, RBAC, and all components
make deploy

# Create the webhook TLS secret
kubectl create secret tls scc-webhook-tls \
  --cert=certs/tls.crt \
  --key=certs/tls.key \
  -n scc-poc

# Patch webhook config with CA bundle
CA_BUNDLE=$(cat certs/ca-bundle.txt)
kubectl patch mutatingwebhookconfiguration scc-webhook \
  --type='json' \
  -p="[{'op': 'replace', 'path': '/webhooks/0/clientConfig/caBundle', 'value': '${CA_BUNDLE}'}]"
```

## Step 4: Label Target Namespaces

```bash
# Only namespaces with this label will be intercepted by the webhook
kubectl label namespace app-team-alpha scc-migration=enabled
kubectl label namespace app-team-beta scc-migration=enabled
```

## Step 5: Create a Migration Plan

```bash
kubectl apply -f deploy/samples/sample-migrationplan.yaml
```

## Step 6: Monitor Progress

```bash
# Watch the migration lifecycle
kubectl get sccmp -n app-team-alpha -w

# View detailed status
kubectl describe sccmigrationplan migrate-anyuid-to-restricted -n app-team-alpha

# Check governance API health
kubectl port-forward svc/governance-api 3000:3000 -n scc-poc
curl http://localhost:3000/healthz
```

---

## Make Targets

```
  build-all           Build all Go binaries
  build-controller    Build the SCC migration controller binary
  build-webhook       Build the admission webhook binary
  deploy              Deploy all components to the cluster
  docker-all          Build all Docker images
  docker-controller   Build controller Docker image
  docker-governance   Build governance API Docker image
  docker-webhook      Build webhook Docker image
  generate-certs      Generate TLS certs for the webhook
  install-crds        Install CRDs into the cluster
  lint                Run Go linter
  sample              Apply the sample SCCMigrationPlan CR
  test                Run Go unit tests
  undeploy            Remove all deployed components
```

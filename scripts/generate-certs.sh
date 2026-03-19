#!/usr/bin/env bash
# ============================================================================
# generate-certs.sh — Generate TLS certificates for the SCC Admission Webhook
#
# This script generates a self-signed CA and a TLS certificate for the webhook
# server. The certificate is valid for the webhook's in-cluster DNS name:
#   scc-webhook.scc-poc.svc
#
# Outputs:
#   - ca.crt / ca.key          — Certificate Authority
#   - tls.crt / tls.key        — Webhook server certificate
#   - ca-bundle.txt            — Base64-encoded CA cert (for webhook config)
#
# Usage:
#   bash scripts/generate-certs.sh
#
# After running, create the Kubernetes Secret:
#   kubectl create secret tls scc-webhook-tls \
#     --cert=certs/tls.crt \
#     --key=certs/tls.key \
#     -n scc-poc
# ============================================================================

set -euo pipefail

# --- Configuration ---
NAMESPACE="scc-poc"
SERVICE_NAME="scc-webhook"
CERT_DIR="certs"
DAYS_VALID=365

# Full DNS name of the webhook service
WEBHOOK_DNS="${SERVICE_NAME}.${NAMESPACE}.svc"
WEBHOOK_DNS_FULL="${SERVICE_NAME}.${NAMESPACE}.svc.cluster.local"

echo "============================================"
echo "  Generating TLS Certificates"
echo "  Service:   ${WEBHOOK_DNS}"
echo "  Output:    ${CERT_DIR}/"
echo "  Validity:  ${DAYS_VALID} days"
echo "============================================"

# Create output directory
mkdir -p "${CERT_DIR}"

# -----------------------------------------------------------------------
# Step 1: Generate the Certificate Authority (CA)
# -----------------------------------------------------------------------
echo ""
echo "[1/4] Generating CA private key..."
openssl genrsa -out "${CERT_DIR}/ca.key" 2048

echo "[2/4] Generating CA certificate..."
openssl req -new -x509 \
  -key "${CERT_DIR}/ca.key" \
  -out "${CERT_DIR}/ca.crt" \
  -days "${DAYS_VALID}" \
  -subj "/CN=SCC Webhook CA/O=SCC-POC"

# -----------------------------------------------------------------------
# Step 2: Generate the webhook server certificate
# -----------------------------------------------------------------------
echo "[3/4] Generating webhook server certificate..."

# Create a CSR config with Subject Alternative Names (SANs)
cat > "${CERT_DIR}/csr.conf" <<EOF
[req]
default_bits = 2048
prompt = no
default_md = sha256
req_extensions = req_ext
distinguished_name = dn

[dn]
CN = ${WEBHOOK_DNS}
O = SCC-POC

[req_ext]
subjectAltName = @alt_names

[alt_names]
DNS.1 = ${SERVICE_NAME}
DNS.2 = ${SERVICE_NAME}.${NAMESPACE}
DNS.3 = ${WEBHOOK_DNS}
DNS.4 = ${WEBHOOK_DNS_FULL}

[v3_ext]
authorityKeyIdentifier = keyid,issuer:always
basicConstraints = CA:FALSE
keyUsage = digitalSignature, keyEncipherment
extendedKeyUsage = serverAuth
subjectAltName = @alt_names
EOF

# Generate server private key
openssl genrsa -out "${CERT_DIR}/tls.key" 2048

# Generate CSR
openssl req -new \
  -key "${CERT_DIR}/tls.key" \
  -out "${CERT_DIR}/tls.csr" \
  -config "${CERT_DIR}/csr.conf"

# Sign the CSR with the CA
openssl x509 -req \
  -in "${CERT_DIR}/tls.csr" \
  -CA "${CERT_DIR}/ca.crt" \
  -CAkey "${CERT_DIR}/ca.key" \
  -CAcreateserial \
  -out "${CERT_DIR}/tls.crt" \
  -days "${DAYS_VALID}" \
  -extensions v3_ext \
  -extfile "${CERT_DIR}/csr.conf"

# -----------------------------------------------------------------------
# Step 3: Generate the base64-encoded CA bundle
# -----------------------------------------------------------------------
echo "[4/4] Generating CA bundle for webhook configuration..."
CA_BUNDLE=$(cat "${CERT_DIR}/ca.crt" | base64 | tr -d '\n')
echo "${CA_BUNDLE}" > "${CERT_DIR}/ca-bundle.txt"

# -----------------------------------------------------------------------
# Cleanup temporary files
# -----------------------------------------------------------------------
rm -f "${CERT_DIR}/csr.conf" "${CERT_DIR}/tls.csr" "${CERT_DIR}/ca.srl"

# -----------------------------------------------------------------------
# Summary
# -----------------------------------------------------------------------
echo ""
echo "============================================"
echo "  Certificates generated successfully!"
echo "============================================"
echo ""
echo "Files:"
echo "  ${CERT_DIR}/ca.crt         — CA certificate"
echo "  ${CERT_DIR}/ca.key         — CA private key"
echo "  ${CERT_DIR}/tls.crt        — Webhook server certificate"
echo "  ${CERT_DIR}/tls.key        — Webhook server private key"
echo "  ${CERT_DIR}/ca-bundle.txt  — Base64-encoded CA bundle"
echo ""
echo "Next steps:"
echo ""
echo "  1. Create the TLS secret in Kubernetes:"
echo "     kubectl create secret tls scc-webhook-tls \\"
echo "       --cert=${CERT_DIR}/tls.crt \\"
echo "       --key=${CERT_DIR}/tls.key \\"
echo "       -n ${NAMESPACE}"
echo ""
echo "  2. Patch the webhook configuration with the CA bundle:"
echo "     kubectl patch mutatingwebhookconfiguration scc-webhook \\"
echo "       --type='json' -p=\"[{'op': 'replace', 'path': '/webhooks/0/clientConfig/caBundle', 'value': '${CA_BUNDLE}'}]\""
echo ""

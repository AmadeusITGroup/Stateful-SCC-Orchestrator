# ============================================================================
# Dockerfile for the Governance API (Node.js)
# ============================================================================

FROM node:18-alpine

WORKDIR /app

# Copy dependency manifests first (layer caching optimisation)
COPY package.json package-lock.json* ./
RUN if [ -f package-lock.json ]; then npm ci --only=production; else npm install --only=production; fi

# Copy application source
COPY server.js ./

# OCI image metadata
LABEL org.opencontainers.image.source="https://github.com/scc-orchestration/scc-poc"
LABEL org.opencontainers.image.description="SCC Governance API — Policy evaluation, RBAC, audit logging, and SCC version registry"
LABEL org.opencontainers.image.licenses="Apache-2.0"
LABEL org.opencontainers.image.vendor="SCC Orchestration Authors"

# Run as non-root user for security
USER node

EXPOSE 3000

CMD ["node", "server.js"]

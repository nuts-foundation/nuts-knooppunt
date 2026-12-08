# Knooppunt Policy Enforcement Point (PEP)
# NGINX with JavaScript module for authorization

FROM nginx:1.31.10-alpine AS runtime

# Alpine fixes that are newer than the base image. The build workflow ignores
# the layer cache for this stage (no-cache-filters), so each build gets them.
RUN apk upgrade --no-cache

# Copy NGINX configuration files
COPY nginx.conf /etc/nginx/nginx.conf
COPY js/authorize.js /etc/nginx/js/authorize.js

# Remove default nginx config
RUN rm -f /etc/nginx/conf.d/default.conf

# Copy config template - official nginx image will process this automatically
# via /docker-entrypoint.d/20-envsubst-on-templates.sh
COPY conf.d/knooppunt.conf /etc/nginx/templates/knooppunt.conf.template

# Create log directory
RUN mkdir -p /var/log/nginx && \
    chown -R nginx:nginx /var/log/nginx

# Set default environment variables
ENV NGINX_PORT=8080 \
    FHIR_BACKEND_HOST=fhir \
    FHIR_BACKEND_PORT=7050 \
    FHIR_BASE_PATH=/fhir \
    FHIR_UPSTREAM_PATH=/fhir \
    KNOOPPUNT_PDP_HOST=knooppunt \
    KNOOPPUNT_PDP_PORT=8081 \
    NUTS_NODE_HOST=knooppunt \
    NUTS_NODE_INTERNAL_PORT=8081 \
    DATA_HOLDER_ORGANIZATION_URA=00000001 \
    DATA_HOLDER_FACILITY_TYPE=Z3

# Expose HTTP port
EXPOSE 8080

# Health check
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s --retries=3 \
    CMD wget --quiet --tries=1 --spider http://localhost:8080/health || exit 1

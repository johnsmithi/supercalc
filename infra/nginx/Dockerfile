# Edge reverse proxy / load balancer.
# Config is baked into the image rather than mounted, so what runs in production
# is what was reviewed and tagged.

FROM nginx:1.27-alpine

RUN apk add --no-cache gettext curl

COPY nginx.conf.template   /etc/nginx/templates/default.conf.template
COPY security-headers.conf /etc/nginx/security-headers.conf
COPY entrypoint.sh         /entrypoint.sh
RUN chmod +x /entrypoint.sh

ENV API_UPSTREAM=api:8080 \
    WEB_UPSTREAM=web:80 \
    RATE_LIMIT_RPS=20 \
    RATE_LIMIT_BURST=40

EXPOSE 80
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
  CMD curl -fsS http://localhost/healthz || exit 1

ENTRYPOINT ["/entrypoint.sh"]

# Production image: build with Node, serve with nginx.
# The final stage contains no Node, no node_modules and no sources — only static files.

# ---------- deps ----------
FROM node:22-alpine AS deps
WORKDIR /app
COPY package.json package-lock.json ./
RUN npm ci

# ---------- build ----------
FROM node:22-alpine AS build
WORKDIR /app
COPY --from=deps /app/node_modules ./node_modules
COPY . .
# Type errors must fail the build: `npm run build` = `tsc -b && vite build`
RUN npm run build

# ---------- runtime ----------
FROM nginx:1.27-alpine AS runtime
RUN apk add --no-cache gettext curl

COPY docker/nginx.conf.template     /etc/nginx/templates/default.conf.template
COPY docker/config.template.js      /etc/nginx/templates/config.template.js
COPY docker/security-headers.conf   /etc/nginx/security-headers.conf
COPY docker/entrypoint.sh           /entrypoint.sh
COPY --from=build /app/dist       /usr/share/nginx/html
RUN chmod +x /entrypoint.sh

# Defaults; override per environment so ONE image serves staging and production.
# No API_UPSTREAM here: this container serves static files only, and /api routing
# belongs to the edge proxy (infra/nginx).
ENV API_URL=/api \
    APP_ENV=production \
    SENTRY_DSN=

EXPOSE 80
HEALTHCHECK --interval=30s --timeout=3s --start-period=5s \
  CMD curl -fsS http://localhost/healthz || exit 1

ENTRYPOINT ["/entrypoint.sh"]

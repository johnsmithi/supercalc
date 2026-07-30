#!/bin/sh
# Renders runtime configuration from container env, then starts nginx.
#
# Vite inlines import.meta.env at BUILD time, which would force one image per
# environment. Instead we generate /config.js at STARTUP, so the same image
# runs in staging and production with different values.
set -eu

envsubst < /etc/nginx/templates/config.template.js \
  > /usr/share/nginx/html/config.js

# Only substitute API_UPSTREAM — nginx's own $uri/$host must survive untouched.
envsubst '${API_UPSTREAM}' < /etc/nginx/templates/default.conf.template \
  > /etc/nginx/conf.d/default.conf

echo "[entrypoint] APP_ENV=${APP_ENV} API_URL=${API_URL} API_UPSTREAM=${API_UPSTREAM}"

exec nginx -g 'daemon off;'

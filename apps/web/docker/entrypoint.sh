#!/bin/sh
# Renders runtime configuration from container env, then starts nginx.
#
# Vite inlines import.meta.env at BUILD time, which would force one image per
# environment. Instead we generate /config.js at STARTUP, so the same image
# runs in staging and production with different values.
set -eu

envsubst < /etc/nginx/templates/config.template.js \
  > /usr/share/nginx/html/config.js

# The static config has no substitutions left (the /api proxy moved to the edge),
# so it is copied verbatim — running envsubst over it would blank nginx's own
# $uri / $host variables.
cp /etc/nginx/templates/default.conf.template /etc/nginx/conf.d/default.conf

echo "[entrypoint] APP_ENV=${APP_ENV} API_URL=${API_URL}"

nginx -t

exec nginx -g 'daemon off;'

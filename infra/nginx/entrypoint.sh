#!/bin/sh
# Renders the edge config from container env, validates it, then starts nginx.
set -eu

# Only these names are substituted. nginx's own $host, $uri, $remote_addr and
# friends must survive envsubst untouched, so an unfiltered substitution would
# blank them out and produce a config that starts but routes wrongly.
envsubst '${API_UPSTREAM} ${WEB_UPSTREAM} ${RATE_LIMIT_RPS} ${RATE_LIMIT_BURST}' \
  < /etc/nginx/templates/default.conf.template \
  > /etc/nginx/conf.d/default.conf

echo "[edge] api=${API_UPSTREAM} web=${WEB_UPSTREAM} rate=${RATE_LIMIT_RPS}r/s burst=${RATE_LIMIT_BURST}"

# Fail fast with a readable message instead of a crash-looping container.
nginx -t

exec nginx -g 'daemon off;'

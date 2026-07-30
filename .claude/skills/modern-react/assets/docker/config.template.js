// Rendered by docker/entrypoint.sh into /usr/share/nginx/html/config.js at container start.
// Loaded by index.html BEFORE the app bundle, so src/shared/config.ts can read it.
window.__APP_CONFIG__ = {
  apiUrl: '${API_URL}',
  environment: '${APP_ENV}',
  sentryDsn: '${SENTRY_DSN}',
};

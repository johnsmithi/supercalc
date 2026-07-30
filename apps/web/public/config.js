// Development defaults. In production docker/entrypoint.sh overwrites this file
// from container env at startup, which is what lets the same image run in
// staging and production without a rebuild.
window.__APP_CONFIG__ = {
  apiUrl: '/api',
  environment: 'development',
  sentryDsn: '',
};

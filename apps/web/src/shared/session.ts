const STORAGE_KEY = 'supercalc.session_id';

const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

/**
 * The session id groups this browser's calculations.
 *
 * Assignment is symmetric with the server: whichever side sees a request first
 * creates the id. Normally the browser supplies one from localStorage; if it is
 * absent or malformed the server mints one, returns it in `X-Session-ID`, and
 * `rememberSessionId` stores that. Either way both sides end up holding the same
 * value — the browser in localStorage, the server in the `sessions` table.
 *
 * It is an opaque grouping key, never authentication: anyone can send any UUID
 * and read that session's history. Real identity needs auth on top.
 */
export function getSessionId(): string {
  const stored = readStored();
  if (stored) return stored;

  const created = crypto.randomUUID();
  writeStored(created);
  return created;
}

export function rememberSessionId(id: string): void {
  if (!UUID_RE.test(id) || id === readStored()) return;
  writeStored(id);
}

function readStored(): string | null {
  try {
    const value = localStorage.getItem(STORAGE_KEY);
    return value && UUID_RE.test(value) ? value : null;
  } catch {
    // Private mode and blocked storage throw on access. A per-tab id is worse
    // than a persistent one but far better than a blank page.
    return null;
  }
}

function writeStored(id: string): void {
  try {
    localStorage.setItem(STORAGE_KEY, id);
  } catch {
    // Ignored for the same reason.
  }
}

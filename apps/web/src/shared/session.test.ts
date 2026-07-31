import { describe, expect, it } from 'vitest';

import { getSessionId, rememberSessionId } from './session';

const STORAGE_KEY = 'supercalc.session_id';
const UUID_RE = /^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$/i;

describe('session id', () => {
  it('creates one on first use and reuses it afterwards', () => {
    const first = getSessionId();

    expect(first).toMatch(UUID_RE);
    expect(localStorage.getItem(STORAGE_KEY)).toBe(first);
    expect(getSessionId()).toBe(first);
  });

  it('adopts the id the server sends back', () => {
    getSessionId();
    const fromServer = '11111111-2222-4333-8444-555555555555';

    rememberSessionId(fromServer);

    expect(getSessionId()).toBe(fromServer);
  });

  // The server mints a new id when the header is absent or malformed, so the
  // browser must not keep handing back a value the server already rejected.
  it('replaces a corrupted stored value instead of sending it', () => {
    localStorage.setItem(STORAGE_KEY, 'not-a-uuid');

    const id = getSessionId();

    expect(id).toMatch(UUID_RE);
    expect(id).not.toBe('not-a-uuid');
  });

  it('ignores a malformed id offered by the server', () => {
    const mine = getSessionId();

    rememberSessionId('nonsense');

    expect(getSessionId()).toBe(mine);
  });

  // Private mode and blocked storage throw on access. A per-tab id is worse
  // than a persistent one but far better than a blank page.
  it('still returns an id when localStorage throws', () => {
    const getItem = Storage.prototype.getItem;
    const setItem = Storage.prototype.setItem;
    Storage.prototype.getItem = () => {
      throw new Error('blocked');
    };
    Storage.prototype.setItem = () => {
      throw new Error('blocked');
    };

    try {
      expect(getSessionId()).toMatch(UUID_RE);
    } finally {
      Storage.prototype.getItem = getItem;
      Storage.prototype.setItem = setItem;
    }
  });
});

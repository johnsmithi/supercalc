import '@testing-library/jest-dom/vitest';
import { afterAll, afterEach, beforeAll } from 'vitest';
import { cleanup } from '@testing-library/react';

import { randomUUID } from 'node:crypto';

import { server } from '@/mocks/server';

// jsdom ships a partial WebCrypto. The session id depends on randomUUID, so
// without this the tests fail on something the browser has had for years.
if (typeof globalThis.crypto?.randomUUID !== 'function') {
  Object.defineProperty(globalThis, 'crypto', {
    value: { ...globalThis.crypto, randomUUID },
    configurable: true,
  });
}

// onUnhandledRequest: 'error' surfaces the request nobody mocked instead of
// letting it hang until the test times out.
beforeAll(() => server.listen({ onUnhandledRequest: 'error' }));

afterEach(() => {
  server.resetHandlers();
  cleanup();
  localStorage.clear();
});

afterAll(() => server.close());

import { setupServer } from 'msw/node';

import { calcHandlers } from './handlers/calc';

/**
 * The same handlers the browser uses in local mode, wired for Node.
 *
 * One mock definition serving dev and tests is what stops them drifting apart —
 * a test that passes against a handler nobody runs proves nothing.
 */
export const server = setupServer(...calcHandlers);

import { setupWorker } from 'msw/browser';

import { calcHandlers } from './handlers/calc';

export const worker = setupWorker(...calcHandlers);

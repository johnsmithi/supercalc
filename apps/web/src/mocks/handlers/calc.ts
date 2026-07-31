import { http, HttpResponse, delay } from 'msw';

import { RECORDED } from '../fixtures/calculations';

const SESSION_HEADER = 'X-Session-ID';

type StoredCalculation = {
  id: string;
  session_id: string;
  expression: string;
  result: number;
  created_at: string;
};

// Deterministic seed, so mock mode is demoable and screenshot-stable.
const store: StoredCalculation[] = [
  {
    id: '00000000-0000-4000-8000-00000000000a',
    session_id: 'mock-session',
    expression: '2+2*2',
    result: 6,
    created_at: '2026-01-01T12:00:00.000Z',
  },
];

function sessionOf(request: Request): string {
  return request.headers.get(SESSION_HEADER) ?? 'mock-session';
}

/** The service's problem+json shape, so error UI is built against the real contract. */
function problem(status: number, title: string, detail: string) {
  return HttpResponse.json(
    { type: 'about:blank', title, status, detail },
    { status, headers: { 'Content-Type': 'application/problem+json' } },
  );
}

export const calcHandlers = [
  http.get('/api/history', async ({ request }) => {
    await delay(200); // keeps loading states honest
    const session = sessionOf(request);

    return HttpResponse.json(
      {
        session_id: session,
        items: store
          .filter((c) => c.session_id === session || c.session_id === 'mock-session')
          .slice()
          .reverse(),
      },
      { headers: { [SESSION_HEADER]: session } },
    );
  }),

  http.post('/api/calc', async ({ request }) => {
    await delay(200);
    const session = sessionOf(request);
    const body = (await request.json()) as { expression?: string };
    const expression = (body.expression ?? '').trim();

    const recorded = RECORDED[expression];

    // No arithmetic here on purpose — see fixtures/calculations.ts. An
    // unrecorded expression is a gap in the transcript, not a bad request, so
    // it says so plainly instead of inventing an answer.
    if (!recorded) {
      return problem(
        501,
        'not recorded',
        `mock mode has no recorded response for "${expression}". ` +
          'Add it to src/mocks/fixtures/calculations.ts, or run against the real service with `make all dev`.',
      );
    }

    if ('error' in recorded) {
      return problem(400, 'invalid request', recorded.error);
    }

    const created: StoredCalculation = {
      id: crypto.randomUUID(),
      session_id: session,
      expression,
      result: recorded.result,
      created_at: new Date().toISOString(),
    };
    store.push(created);

    return HttpResponse.json(created, { status: 201, headers: { [SESSION_HEADER]: session } });
  }),
];

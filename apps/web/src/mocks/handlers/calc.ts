import { http, HttpResponse, delay } from 'msw';

import { evaluate } from '../evaluate';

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
    const expression = body.expression ?? '';

    const result = evaluate(expression);
    if (result === null) {
      // Same problem+json shape as the service, so error UI is developed
      // against the real contract.
      return HttpResponse.json(
        {
          type: 'about:blank',
          title: 'invalid request',
          status: 400,
          detail: 'expression is malformed: invalid',
        },
        { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
      );
    }

    const created: StoredCalculation = {
      id: crypto.randomUUID(),
      session_id: session,
      expression,
      result,
      created_at: new Date().toISOString(),
    };
    store.push(created);

    return HttpResponse.json(created, { status: 201, headers: { [SESSION_HEADER]: session } });
  }),
];

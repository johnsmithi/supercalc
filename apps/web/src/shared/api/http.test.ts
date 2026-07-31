import { http as mswHttp, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';

import { server } from '@/mocks/server';
import { ApiError, http, SESSION_HEADER } from './http';

describe('http client', () => {
  it('sends the session id on every request', async () => {
    let seen: string | null = null;
    server.use(
      mswHttp.get('/api/probe', ({ request }) => {
        seen = request.headers.get(SESSION_HEADER);
        return HttpResponse.json({ ok: true });
      }),
    );

    await http.get('/probe');

    expect(seen).toMatch(/^[0-9a-f-]{36}$/i);
  });

  // The server mints an id when the browser has none. Adopting it is what keeps
  // both sides holding the same value.
  it('adopts the session id the server returns', async () => {
    const assigned = '99999999-8888-4777-8666-555555555555';
    server.use(
      mswHttp.get('/api/probe', () =>
        HttpResponse.json({ ok: true }, { headers: { [SESSION_HEADER]: assigned } }),
      ),
    );

    await http.get('/probe');

    expect(localStorage.getItem('supercalc.session_id')).toBe(assigned);
  });

  it('turns problem+json into an ApiError carrying the field list', async () => {
    server.use(
      mswHttp.post('/api/probe', () =>
        HttpResponse.json(
          {
            type: 'about:blank',
            title: 'invalid request',
            status: 400,
            detail: 'expression is malformed: invalid',
            fields: [{ field: 'expression', message: 'required' }],
          },
          { status: 400, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    );

    const error = await http.post('/probe', {}).catch((e: unknown) => e);

    expect(error).toBeInstanceOf(ApiError);
    expect(error).toMatchObject({
      status: 400,
      title: 'invalid request',
      detail: 'expression is malformed: invalid',
      fields: [{ field: 'expression', message: 'required' }],
    });
  });

  // An error page from a proxy is not JSON. Failing to parse it must not
  // replace a useful status with a parser stack trace.
  it('survives an error response that is not JSON', async () => {
    server.use(
      mswHttp.get('/api/probe', () => new HttpResponse('<html>502</html>', { status: 502 })),
    );

    const error = (await http.get('/probe').catch((e: unknown) => e)) as ApiError;

    expect(error).toBeInstanceOf(ApiError);
    expect(error.status).toBe(502);
  });

  it('drops empty query parameters instead of sending blanks', async () => {
    let url = '';
    server.use(
      mswHttp.get('/api/probe', ({ request }) => {
        url = request.url;
        return HttpResponse.json({ ok: true });
      }),
    );

    await http.get('/probe', { params: { limit: 20, status: '', missing: undefined } });

    expect(url).toContain('limit=20');
    expect(url).not.toContain('status=');
    expect(url).not.toContain('missing');
  });
});

import { http, HttpResponse } from 'msw';
import { describe, expect, it } from 'vitest';
import { screen } from '@testing-library/react';

import { server } from '@/mocks/server';
import { renderWithProviders } from '../../../tests/render';
import { CalcPage } from './CalcPage';

describe('CalcPage', () => {
  // The history request on mount is what starts the session server-side, so a
  // page that renders without issuing it is broken even if it looks fine.
  it('loads history on mount and lists what came back', async () => {
    renderWithProviders(<CalcPage />);

    expect(await screen.findByText(/2\+2\*2/)).toBeInTheDocument();
  });

  it('shows an empty state rather than a blank area', async () => {
    server.use(
      http.get('/api/history', () => HttpResponse.json({ session_id: 'x', items: [] })),
    );

    renderWithProviders(<CalcPage />);

    expect(await screen.findByText(/nothing yet/i)).toBeInTheDocument();
  });

  it('reports a failure to load history instead of showing an empty list', async () => {
    server.use(
      http.get('/api/history', () =>
        HttpResponse.json(
          { type: 'about:blank', title: 'internal error', status: 500 },
          { status: 500, headers: { 'Content-Type': 'application/problem+json' } },
        ),
      ),
    );

    renderWithProviders(<CalcPage />);

    expect(await screen.findByRole('alert')).toHaveTextContent(/could not load history/i);
  });

  it('shows the session id, so the history on screen can be traced to a row', async () => {
    renderWithProviders(<CalcPage />);

    await screen.findByText(/2\+2\*2/);
    expect(screen.getByText(/^[0-9a-f-]{36}$/i)).toBeInTheDocument();
  });
});

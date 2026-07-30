import { StrictMode } from 'react';
import { createRoot } from 'react-dom/client';
import { RouterProvider } from 'react-router';

import { Providers } from '@/app/providers';
import { router } from '@/app/router';
import { isMockMode } from '@/shared/config';
import './index.css';

async function bootstrap() {
  // Dynamic import: this keeps MSW and every fixture out of the production
  // bundle entirely.
  if (isMockMode) {
    const { worker } = await import('@/mocks/browser');
    await worker.start({ onUnhandledRequest: 'warn' });
  }

  const container = document.getElementById('root');
  if (!container) throw new Error('#root is missing from index.html');

  createRoot(container).render(
    <StrictMode>
      <Providers>
        <RouterProvider router={router} />
      </Providers>
    </StrictMode>,
  );
}

void bootstrap();

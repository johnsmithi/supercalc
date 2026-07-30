import { createBrowserRouter } from 'react-router';

import { CalcPage } from '@/features/calc';
import { RootLayout } from './layouts/RootLayout';

export const router = createBrowserRouter([
  {
    element: <RootLayout />,
    children: [{ index: true, element: <CalcPage /> }],
  },
]);

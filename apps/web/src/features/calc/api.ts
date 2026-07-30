import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query';

import { http } from '@/shared/api/http';
import { calculationSchema, historySchema, type Calculation, type History } from './model';

// A key factory per feature prevents the classic bug where one place
// invalidates ['history'] and another cached under ['calc-history'], so the UI
// silently goes stale.
export const calcKeys = {
  all: ['calc'] as const,
  history: (limit: number) => [...calcKeys.all, 'history', limit] as const,
};

/**
 * Loads the session's history.
 *
 * This runs on mount, which is the point: opening the page sends a request, and
 * that request is what creates the session row, the trace and the metrics on the
 * server. There is no separate "ping" endpoint to keep in sync.
 */
export function useHistory(limit = 20) {
  return useQuery<History>({
    queryKey: calcKeys.history(limit),
    queryFn: async () => historySchema.parse(await http.get('/history', { params: { limit } })),
  });
}

export function useCalculate() {
  const queryClient = useQueryClient();

  return useMutation<Calculation, Error, string>({
    mutationFn: async (expression) =>
      calculationSchema.parse(await http.post('/calc', { expression })),
    onSuccess: () => queryClient.invalidateQueries({ queryKey: calcKeys.all }),
  });
}

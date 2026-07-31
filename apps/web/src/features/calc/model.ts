import { z } from 'zod';

// Responses are parsed at the boundary, so a backend field rename fails loudly
// in one place instead of rendering `undefined` three components deep.
export const calculationSchema = z.object({
  id: z.string(),
  session_id: z.string(),
  expression: z.string(),
  result: z.number(),
  created_at: z.coerce.date(),
});

export const historySchema = z.object({
  session_id: z.string(),
  items: z.array(calculationSchema),
});

export type Calculation = z.infer<typeof calculationSchema>;
export type History = z.infer<typeof historySchema>;

/**
 * Mirrors domain.MaxExpressionLen in the service. Duplicated deliberately: it
 * is an input guard so the keypad stops accepting characters the service will
 * reject anyway — not a second rule. The service still enforces it, and stays
 * the only thing that decides.
 */
export const MAX_EXPRESSION_LEN = 256;

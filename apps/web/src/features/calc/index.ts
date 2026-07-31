// The feature's public surface. Nothing outside imports its internals — the
// ESLint rule on @/features/*/* enforces it, and it is what keeps the feature
// deletable.
export { CalcPage } from './CalcPage';
export { Calculator } from './Calculator';
export { useHistory, useCalculate, calcKeys } from './api';
export type { Calculation, History } from './model';

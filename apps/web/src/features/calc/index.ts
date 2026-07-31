// The feature's public surface. Nothing outside imports its internals — the
// ESLint rule on @/features/*/* enforces it, and it is what keeps the feature
// deletable. One export, because one thing is actually needed outside.
export { CalcPage } from './CalcPage';

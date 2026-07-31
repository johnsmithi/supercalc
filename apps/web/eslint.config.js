import js from '@eslint/js';
import globals from 'globals';
import ts from 'typescript-eslint';
import reactHooks from 'eslint-plugin-react-hooks';

export default ts.config(
  {
    // `public/` is static assets served verbatim (the MSW worker, and config.js
    // which is a plain browser global script, not a module). `docker/` holds an
    // envsubst template that is not valid JS until the container renders it.
    ignores: ['dist', 'public', 'docker'],
  },

  js.configs.recommended,
  ...ts.configs.recommended,
  // eslint-plugin-react-hooks 7 still ships the eslintrc-shaped configs at the
  // top level; the flat-config ones live under `configs.flat`. Picking the
  // wrong one fails with a "plugins must be an object" error.
  reactHooks.configs.flat['recommended-latest'],

  {
    files: ['**/*.{ts,tsx}'],
    languageOptions: {
      ecmaVersion: 2022,
      globals: globals.browser,
    },
    rules: {
      // Features expose a public surface through index.ts; reaching into
      // another feature's internals is what makes them undeletable.
      'no-restricted-imports': [
        'error',
        {
          patterns: [
            {
              group: ['@/features/*/*'],
              message: 'Import the feature root (@/features/x), not its internals.',
            },
          ],
        },
      ],
      '@typescript-eslint/no-unused-vars': ['error', { argsIgnorePattern: '^_' }],

      // The arithmetic has exactly one implementation, in the Go service. These
      // three are how a second one gets smuggled back in — a "quick" mock
      // evaluator that then drifts from the real parser without anyone noticing.
      'no-eval': 'error',
      'no-new-func': 'error',
      'no-implied-eval': 'error',
    },
  },
);

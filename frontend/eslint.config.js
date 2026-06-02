// ESLint flat config for the Reservation System frontend.
// Extends the scaffold Vite generated in T002 with project rules and
// Prettier integration (T006).
//
// Layering: js.recommended → typescript-eslint.recommended → react plugins
// → prettier last (eslint-config-prettier disables any rule that conflicts
// with Prettier so formatting has exactly one source of truth).

import js from '@eslint/js';
import globals from 'globals';
import reactHooks from 'eslint-plugin-react-hooks';
import reactRefresh from 'eslint-plugin-react-refresh';
import tseslint from 'typescript-eslint';
import prettier from 'eslint-config-prettier';
import { defineConfig, globalIgnores } from 'eslint/config';

export default defineConfig([
  globalIgnores(['dist', 'coverage']),
  {
    files: ['**/*.{ts,tsx}'],
    extends: [
      js.configs.recommended,
      tseslint.configs.recommended,
      reactHooks.configs.flat.recommended,
      reactRefresh.configs.vite,
      prettier, // MUST stay last so it overrides earlier formatting rules.
    ],
    languageOptions: {
      globals: globals.browser,
    },
    rules: {
      // Quiet placeholder noise without losing the signal for real prints.
      // Tests can override via the test-files block below.
      'no-console': ['warn', { allow: ['warn', 'error'] }],
      // Allow intentionally-unused names by prefixing with underscore — common
      // in callbacks like (event) => {} we don't read.
      '@typescript-eslint/no-unused-vars': [
        'error',
        { argsIgnorePattern: '^_', varsIgnorePattern: '^_' },
      ],
    },
  },
  {
    // Tests routinely log diagnostic output; don't warn on it.
    files: ['**/*.test.{ts,tsx}', '**/*.spec.{ts,tsx}'],
    rules: {
      'no-console': 'off',
    },
  },
]);

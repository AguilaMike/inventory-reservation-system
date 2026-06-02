/// <reference types="vitest/config" />
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

// https://vite.dev/config/
export default defineConfig({
  plugins: [react()],
  test: {
    // jsdom gives the WS client a DOM-like global (WebSocket is still
    // injected per-test via socketFactory, but jsdom provides timers/fetch
    // hooks MSW relies on). globals lets tests use describe/it/expect
    // without importing them.
    environment: 'jsdom',
    globals: true,
    // Under WSL2 on a /mnt/c Windows-mounted path, Vitest's worker handshake
    // times out (any pooled worker hangs ~60s). poolOptions.threads
    // singleThread runs the suite in the main thread with NO worker spawn —
    // empirically the only config that runs here. isolate:false skips
    // per-file teardown (safe for this small, side-effect-free suite). The
    // Vitest 4 "poolOptions deprecated" warning is benign: the top-level
    // equivalents (maxWorkers / fileParallelism) still spawn a worker and
    // re-trigger the hang, so this nested form is kept deliberately.
    pool: 'threads',
    isolate: false,
    // poolOptions is still honored at runtime in 4.1.8 but dropped from the
    // public type, so it's spread in via a cast to keep tsc happy without
    // losing the only working WSL config.
    ...({ poolOptions: { threads: { singleThread: true } } } as object),
  },
});

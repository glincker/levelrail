import path from 'node:path'
import { defineConfig } from 'vitest/config'
import react from '@vitejs/plugin-react'
import { docsManifestPlugin } from './vite-plugins/docsManifest.js'

// Deliberately not vite.config.ts's own tanstackRouter plugin: that
// plugin generates routeTree.gen.ts from src/routes at build time, which
// component tests never need since they exercise components directly,
// not the router.
const asyncTimeoutMs = Number(process.env.TEST_ASYNC_TIMEOUT_MS ?? 4000)

export default defineConfig({
  plugins: [react(), docsManifestPlugin()],
  resolve: {
    alias: {
      '@': path.resolve(import.meta.dirname, './src'),
    },
  },
  test: {
    environment: 'jsdom',
    // @glinui/ui ships extensionless ESM imports that Node cannot load; Vite must transform it.
    server: { deps: { inline: ['@glinui/ui'] } },
    setupFiles: ['./src/test/setup.ts'],
    // Running every test file in its own worker (vitest's default)
    // spins up a fresh jsdom environment per file; under a resource-
    // constrained runner (this sandbox, shared CI runners) that
    // contention alone pushes React Query-driven async assertions like
    // findByText past their default timeout, a real, repeatedly-observed
    // flake (RamFitBadge.test.tsx) that has nothing to do with the
    // component or test logic. Serializing file execution here makes
    // this the actual default for every invocation (CI's plain
    // `npm test`, not just a --no-file-parallelism flag someone has to
    // remember to pass).
    // CI keeps this off (constrained shared runners are what flaked). Local
    // runs use a capped worker pool: full suite 750s serial, about 210s.
    fileParallelism: !process.env.CI,
    maxWorkers: Number(process.env.VITEST_MAX_WORKERS ?? 6),
    // CI only, so local runs still fail loudly. Vitest's github-actions
    // reporter (on by default in Actions) lists retried tests under
    // "Flaky Tests" in the job summary, so a retry is visible, not hidden.
    retry: process.env.CI ? 2 : 0,
    // One knob for findBy/waitFor and the per-test limit: lazy routes and
    // i18n namespaces compile on first import, which outlasts the 1s
    // Testing Library default on a loaded 4-core runner.
    testTimeout: asyncTimeoutMs * 5,
    env: { TEST_ASYNC_TIMEOUT_MS: String(asyncTimeoutMs) },
    // Opt in with --coverage; needs @vitest/coverage-v8 matching the vitest version.
    // json-summary feeds scripts, lcov feeds Codecov and editors.
    coverage: {
      provider: 'v8',
      reporter: ['text-summary', 'json-summary', 'lcov'],
      reportsDirectory: process.env.VITEST_COVERAGE_DIR ?? './coverage',
      include: ['src/**/*.{ts,tsx}'],
      exclude: [
        'src/**/*.test.{ts,tsx}',
        'src/test/**',
        'src/routeTree.gen.ts',
      ],
    },
  },
})

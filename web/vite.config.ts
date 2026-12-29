import path from 'node:path'
import { defineConfig } from 'vite'
import react, { reactCompilerPreset } from '@vitejs/plugin-react'
import babel from '@rolldown/plugin-babel'
import tailwindcss from '@tailwindcss/vite'
import { tanstackRouter } from '@tanstack/router-plugin/vite'
import { visualizer } from 'rollup-plugin-visualizer'
import { docsManifestPlugin } from './vite-plugins/docsManifest.js'
import { docsAssetsPlugin } from './vite-plugins/docsAssets.js'
import { docsRawSplitPlugin } from './vite-plugins/docsRawSplit.js'
import { foldColorMixFallbackPlugin } from './vite-plugins/foldColorMixFallback.js'
import { precompressPlugin } from './vite-plugins/precompress.js'
import {
  localeChunkName,
  withoutLocaleChunks,
} from './vite-plugins/localeGroups.js'
import { mermaidDagreLayoutPlugin } from './vite-plugins/mermaidDagreLayout.js'

// index.html already links the $initial groups, so lazy imports need not list them again.
const INITIAL_CHUNK_RE =
  /(?:^|\/)(rolldown-runtime|react|tanstack|vendor|icons|ui-kit|shell)-[\w-]{8}\.(js|css)$/

// https://vite.dev/config/
export default defineConfig({
  build: {
    modulePreload: {
      // The html host keeps its links: they are what preloads those groups.
      resolveDependencies: (_url, deps, { hostType }) =>
        hostType === 'html'
          ? deps
          : withoutLocaleChunks(deps).filter(
              (dep) => !INITIAL_CHUNK_RE.test(dep),
            ),
    },
    // Off by default (including for release.yml's build): the manifest
    // is only useful to scripts/check-bundle-size.js's mermaid-chunk
    // exemption, not to the shipped app, and would otherwise get pulled
    // into the embedded binary by handler.go's `//go:embed all:dist`.
    // CI's web-check job sets BUNDLE_MANIFEST=true right before running
    // that check.
    manifest: process.env.BUNDLE_MANIFEST === 'true',
    rolldownOptions: {
      // @glinui/ui omits "sideEffects": false, so its barrel would otherwise pull every Radix package.
      treeshake: {
        moduleSideEffects: [
          { test: /node_modules[\\/]@glinui[\\/]ui[\\/]/, sideEffects: false },
        ],
      },
      output: {
        // $initial-tagged groups merge only the first-paint graph; lazy-only
        // modules keep splitting per route. Per-module chunks cost one round trip each.
        codeSplitting: {
          groups: [
            // Source layout and loaders stay per namespace; only the output is merged.
            {
              name: (id: string) => localeChunkName(id),
              test: (id: string) =>
                process.env.BUNDLE_LOCALE_GROUPS !== 'off' &&
                localeChunkName(id) !== null,
              priority: 15,
            },
            {
              name: 'react',
              test: /node_modules[\\/](react|react-dom|scheduler)[\\/]/,
              priority: 40,
            },
            {
              name: 'tanstack',
              test: /node_modules[\\/]@tanstack[\\/]/,
              tags: ['$initial'],
              priority: 30,
            },
            {
              name: 'icons',
              test: /node_modules[\\/]@thesvg[\\/]ui-react[\\/]/,
              tags: ['$initial'],
              priority: 30,
            },
            {
              name: 'vendor',
              test: /node_modules[\\/]/,
              tags: ['$initial'],
              priority: 20,
            },
            {
              name: 'ui-kit',
              test: /src[\\/]components[\\/]ui[\\/]/,
              tags: ['$initial'],
              priority: 12,
            },
            {
              name: 'shell',
              test: /src[\\/]/,
              tags: ['$initial'],
              priority: 10,
            },
            // Lazy pieces nearly every route shares: one chunk keeps the preload map short.
            {
              name: 'page-kit',
              test: /(src|node_modules)[\\/]/,
              minShareCount: Number(process.env.BUNDLE_PAGE_KIT_SHARE) || 150,
              priority: 5,
            },
          ],
        },
      },
    },
  },
  // Per-key named exports of locale JSON are unused and repeat every top-level key.
  json: { namedExports: false, stringify: false },
  server: {
    // src/lib/docsContent.ts imports ../../../docs/**/*.md; Vite 8 refuses
    // to serve files outside this list, so the Help page 403s without it.
    fs: { allow: [path.resolve(import.meta.dirname, '..')] },
    // Dev-server only: `vite build`'s output never reads this block, so
    // there's no risk of a hardcoded localhost target leaking into the
    // embedded production frontend. Without this, `npm run dev` has no
    // way to reach the Go backend's API at all (it serves only the
    // frontend on its own port), which is also a prerequisite for
    // APP_DEV_MODE to matter in practice: see
    // internal/api/devmode.go's doc comment for the auth-bypass side of
    // this pairing.
    proxy: {
      '/api': {
        target: `http://localhost:${process.env.LOCAL_API_PORT ?? '8080'}`,
        changeOrigin: false, // keep the browser Host so the API same-origin CSRF check passes in dev
        ws: true, // app terminals and the CLI console are WebSockets
      },
    },
  },
  resolve: {
    alias: {
      // shadcn/ui's import alias convention, matching tsconfig.app.json's
      // "@/*" path mapping so editor and bundler resolution agree.
      '@': path.resolve(import.meta.dirname, './src'),
    },
  },
  plugins: [
    // Must come before @vitejs/plugin-react per TanStack Router docs: it
    // generates routeTree.gen.ts and (with autoCodeSplitting) splits each
    // route file's component/loader/pendingComponent/errorComponent into
    // its own chunk, which is what keeps the dashboard from shipping the
    // log viewer's bundle without hand-written React.lazy() at every
    // route boundary.
    tanstackRouter({
      target: 'react',
      autoCodeSplitting: true,
      codeSplittingOptions: {
        defaultBehavior: [
          [
            'component',
            'pendingComponent',
            'errorComponent',
            'notFoundComponent',
          ],
          // Loaders pull query modules; splitting keeps them out of first load.
          ['loader'],
        ],
      },
      routesDirectory: './src/routes',
      // Colocated tests are not routes; scanning them logs missing-Route warnings.
      routeFileIgnorePattern: '\\.test\\.(ts|tsx)$',
      generatedRouteTree: './src/routeTree.gen.ts',
    }),
    react(),
    // Annotation mode: only functions marked "use memo" are compiled.
    babel({
      presets: [reactCompilerPreset({ compilationMode: 'annotation' })],
    }),
    tailwindcss(),
    docsManifestPlugin(),
    docsAssetsPlugin(),
    docsRawSplitPlugin(),
    mermaidDagreLayoutPlugin(),
    foldColorMixFallbackPlugin(),
    precompressPlugin(),
    // Emits web/dist/stats.html, a treemap of final chunk sizes. Gated
    // behind ANALYZE so it doesn't run on every plain `npm run build`, only
    // an explicit `ANALYZE=true npm run build`. The actual budget
    // enforcement is scripts/check-bundle-size.js, run in CI's web-check
    // job; this plugin is just the manual-inspection visibility half.
    process.env.ANALYZE
      ? visualizer({
          filename: 'dist/stats.html',
          gzipSize: true,
          brotliSize: true,
        })
      : null,
  ],
})

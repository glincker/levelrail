// Serves docs/assets/ (screenshots referenced from markdown via
// resolveDocImageSrc, web/src/lib/docsLinks.ts) at the /docs-assets/ URL
// prefix, both in dev (a server middleware reading straight off disk) and
// in the built app (copied into dist/docs-assets/ at build time, so the
// Go binary's `//go:embed all:dist` picks it up like every other asset).
// Only docs/assets/ is copied, not all of docs/, which is already bundled
// separately via docsManifestPlugin's virtual module.
import {
  createReadStream,
  existsSync,
  readdirSync,
  readFileSync,
  statSync,
} from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import type { Plugin } from 'vite'

const docsAssetsDir = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '../../docs/assets',
)

const URL_PREFIX = '/docs-assets/'
const docsDir = path.resolve(docsAssetsDir, '..')
const srcDir = path.resolve(docsAssetsDir, '../../web/src')

const RASTER = new Set(['.png', '.jpg', '.jpeg', '.webp', '.gif'])
const MD_IMAGE = /\]\(\s*<?([^)\s>]+\.(?:png|jpe?g|gif|webp))/gi
const LITERAL = /\/docs-assets\/([A-Za-z0-9_./@-]+)/g

function walkFiles(dir: string, exts: Set<string>, skip: string[]): string[] {
  const out: string[] = []
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) {
      if (!skip.includes(entry.name)) out.push(...walkFiles(full, exts, skip))
    } else if (exts.has(path.extname(entry.name).toLowerCase())) {
      out.push(full)
    }
  }
  return out
}

// Rasters no in-app doc image or source literal can reach (light variants,
// marketing art for other sites) only bloat the embedded binary, so they
// are left out of the build.
export function referencedDocRasters(
  docs: string = docsDir,
  src: string = srcDir,
): Set<string> {
  const refs = new Set<string>()
  const add = (rel: string) => {
    const clean = rel.split(/[?#]/)[0]
    if (RASTER.has(path.extname(clean).toLowerCase())) refs.add(clean)
  }
  for (const file of walkFiles(docs, new Set(['.md']), ['assets'])) {
    const text = readFileSync(file, 'utf8')
    const rel = path.relative(docs, file).split(path.sep).join('/')
    const dirRel = path.posix.dirname(rel)
    for (const m of text.matchAll(MD_IMAGE)) {
      const href = m[1]
      if (/^[a-z][a-z0-9+.-]*:/i.test(href)) continue
      if (href.startsWith(URL_PREFIX)) {
        add(href.slice(URL_PREFIX.length))
        continue
      }
      const resolved = path.posix.normalize(path.posix.join(dirRel, href))
      add(
        resolved.startsWith('assets/')
          ? resolved.slice('assets/'.length)
          : resolved,
      )
    }
  }
  const code = new Set(['.ts', '.tsx', '.html', '.json'])
  for (const file of walkFiles(src, code, ['node_modules'])) {
    if (/\.test\.[tj]sx?$/.test(file)) continue
    for (const m of readFileSync(file, 'utf8').matchAll(LITERAL)) add(m[1])
  }
  return refs
}

const CONTENT_TYPES: Record<string, string> = {
  '.png': 'image/png',
  '.jpg': 'image/jpeg',
  '.jpeg': 'image/jpeg',
  '.svg': 'image/svg+xml',
  '.webp': 'image/webp',
  '.gif': 'image/gif',
}

function walk(dir: string, base = ''): string[] {
  let out: string[] = []
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const rel = base ? `${base}/${entry.name}` : entry.name
    if (entry.isDirectory()) {
      out = out.concat(walk(path.join(dir, entry.name), rel))
    } else {
      out.push(rel)
    }
  }
  return out
}

export function docsAssetsPlugin(): Plugin {
  return {
    name: 'docs-assets',
    configureServer(server) {
      server.middlewares.use(URL_PREFIX, (req, res, next) => {
        const rel = decodeURIComponent((req.url ?? '').split('?')[0]).replace(
          /^\/+/,
          '',
        )
        const filePath = path.join(docsAssetsDir, rel)
        if (
          !filePath.startsWith(docsAssetsDir) ||
          !existsSync(filePath) ||
          !statSync(filePath).isFile()
        ) {
          next()
          return
        }
        const contentType = CONTENT_TYPES[path.extname(filePath).toLowerCase()]
        if (contentType) res.setHeader('Content-Type', contentType)
        createReadStream(filePath).pipe(res)
      })
    },
    generateBundle() {
      if (!existsSync(docsAssetsDir)) return
      const refs = referencedDocRasters()
      for (const rel of walk(docsAssetsDir)) {
        if (RASTER.has(path.extname(rel).toLowerCase()) && !refs.has(rel)) {
          continue
        }
        this.emitFile({
          type: 'asset',
          fileName: `docs-assets/${rel}`,
          source: readFileSync(path.join(docsAssetsDir, rel)),
        })
      }
    },
  }
}

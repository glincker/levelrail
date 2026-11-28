// Release-embed step: run after `vite build` and the bundle checks. Keeps only
// .br/.gz siblings of compressible files so the Go binary embeds less; the
// server (web/static.go) rebuilds the raw bytes from .gz for clients with no encoding.
import { brotliCompressSync, constants, gzipSync } from 'node:zlib'
import {
  existsSync,
  readdirSync,
  readFileSync,
  rmSync,
  statSync,
  writeFileSync,
} from 'node:fs'
import path from 'node:path'

// Must match compressibleExt in web/static.go.
const COMPRESSIBLE = new Set([
  '.js',
  '.mjs',
  '.css',
  '.html',
  '.svg',
  '.json',
  '.map',
  '.txt',
  '.xml',
  '.webmanifest',
])
const MIN_BYTES = Number(process.env.PACK_EMBED_MIN_BYTES ?? 1024)

function walk(dir) {
  const out = []
  for (const entry of readdirSync(dir, { withFileTypes: true })) {
    const full = path.join(dir, entry.name)
    if (entry.isDirectory()) out.push(...walk(full))
    else out.push(full)
  }
  return out
}

const dist = path.resolve(process.argv[2] ?? 'dist')
if (
  !existsSync(path.join(dist, 'index.html')) &&
  !existsSync(path.join(dist, 'index.html.gz'))
) {
  console.error(
    `pack-embed: ${dist} has no index.html, run the web build first`,
  )
  process.exit(1)
}

let packed = 0
let before = 0
let after = 0
for (const file of walk(dist)) {
  if (!COMPRESSIBLE.has(path.extname(file).toLowerCase())) continue
  if (!existsSync(file) || statSync(file).size < MIN_BYTES) continue
  const data = readFileSync(file)
  // level 9 and the zero mtime zlib writes keep the output reproducible.
  const gz = gzipSync(data, { level: 9 })
  writeFileSync(`${file}.gz`, gz)
  if (!existsSync(`${file}.br`)) {
    const br = brotliCompressSync(data, {
      params: {
        [constants.BROTLI_PARAM_QUALITY]: 11,
        [constants.BROTLI_PARAM_SIZE_HINT]: data.length,
      },
    })
    writeFileSync(`${file}.br`, br)
  }
  rmSync(file)
  packed++
  before += data.length
  after += gz.length + statSync(`${file}.br`).size
}
console.log(
  `pack-embed: ${packed} files packed, ${(before / 1e6).toFixed(1)} MB raw -> ${(after / 1e6).toFixed(1)} MB br+gz`,
)

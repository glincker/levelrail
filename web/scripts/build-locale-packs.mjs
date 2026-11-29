#!/usr/bin/env node
// Builds one unsigned add-on language pack per non-English locale. Output is deterministic:
// sorted entries, fixed mtime, no uid or gid, so a rerun gives byte-identical files.
import { createHash } from 'node:crypto'
import { mkdirSync, readdirSync, readFileSync, writeFileSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'
import { gzipSync } from 'node:zlib'
import {
  languageDirs,
  loadBaseline,
  LOCALES_DIR,
} from '../src/i18n/localeCheck.mjs'

const BASELINE_DIR = path.join(
  path.dirname(LOCALES_DIR),
  'i18n',
  'missingBaseline',
)
const MANIFEST = 'addon.yaml'
const PUBLISHER = 'levelrail'
const RTL = new Set(['ar', 'he', 'fa', 'ur'])
const VERSION = /^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.-]{1,20})?$/
const BLOCK = 512

const sha256 = (buf) => createHash('sha256').update(buf).digest('hex')

// Manifest ids are lowercase (pt-BR becomes lang-pt-br); the entry keeps the real tag.
export const packId = (code) => `lang-${code.toLowerCase()}`

export function directionFor(code) {
  return RTL.has(code.split('-')[0].toLowerCase()) ? 'rtl' : 'ltr'
}

function octal(value, width) {
  return `${value.toString(8).padStart(width - 1, '0')}\0`
}

function tarEntry(name, data) {
  const head = Buffer.alloc(BLOCK)
  head.write(name, 0, 'latin1')
  head.write(octal(0o644, 8), 100, 'latin1')
  head.write(octal(0, 8), 108, 'latin1')
  head.write(octal(0, 8), 116, 'latin1')
  head.write(octal(data.length, 12), 124, 'latin1')
  head.write(octal(0, 12), 136, 'latin1')
  head.write('        ', 148, 'latin1')
  head.write('0', 156, 'latin1')
  head.write('ustar\x0000', 257, 'latin1')
  let sum = 0
  for (const b of head) sum += b
  head.write(`${sum.toString(8).padStart(6, '0')}\0 `, 148, 'latin1')
  const pad = Buffer.alloc((BLOCK - (data.length % BLOCK)) % BLOCK)
  return Buffer.concat([head, data, pad])
}

export function packTar(entries) {
  const sorted = [...entries].sort((a, b) => (a.name < b.name ? -1 : 1))
  return Buffer.concat([
    ...sorted.map((e) => tarEntry(e.name, e.data)),
    Buffer.alloc(BLOCK * 2),
  ])
}

export function gzipStable(buf) {
  const out = gzipSync(buf, { level: 9 })
  // Bytes 4 to 9 are mtime, extra flags and OS: pin them so the host does not leak in.
  out.fill(0, 4, 8)
  out[8] = 2
  out[9] = 3
  return out
}

export function manifestYaml({ id, version, minLevelrail, code, files }) {
  const lines = [
    'api_version: 1',
    `id: ${id}`,
    'kind: language',
    `version: ${version}`,
    `min_levelrail: ${minLevelrail}`,
    `publisher: ${PUBLISHER}`,
    'entry:',
    `  locale: ${code}`,
    `  dir: ${directionFor(code)}`,
    'files:',
    ...files.map(
      (f) => `  - { path: ${f.path}, sha256: "${f.sha256}", size: ${f.size} }`,
    ),
  ]
  return `${lines.join('\n')}\n`
}

// Namespaces a pack may carry: present in en, non-empty, and not baselined as missing.
export function packNamespaces(code, { localesDir, baselineDir, only }) {
  const skip = new Set(
    loadBaseline(code, baselineDir).missing.map((m) => m.split(':')[0]),
  )
  const en = new Set(readdirSync(path.join(localesDir, 'en')))
  const out = []
  for (const f of readdirSync(path.join(localesDir, code)).sort()) {
    if (!f.endsWith('.json') || !en.has(f)) continue
    const ns = f.slice(0, -'.json'.length)
    if (skip.has(ns) || (only.length > 0 && !only.includes(ns))) continue
    const data = readFileSync(path.join(localesDir, code, f))
    if (Object.keys(JSON.parse(data.toString('utf8'))).length === 0) continue
    out.push({ path: f, data })
  }
  return out
}

export function buildPack(code, opts) {
  const version = opts.version
  const files = packNamespaces(code, opts)
  if (files.length === 0) return null
  const id = packId(code)
  const manifest = manifestYaml({
    id,
    version,
    minLevelrail: opts.minLevelrail,
    code,
    files: files.map((f) => ({
      path: f.path,
      sha256: sha256(f.data),
      size: f.data.length,
    })),
  })
  const manifestRaw = Buffer.from(manifest, 'utf8')
  const tgz = gzipStable(
    packTar([
      { name: MANIFEST, data: manifestRaw },
      ...files.map((f) => ({ name: f.path, data: f.data })),
    ]),
  )
  return { id, base: `${id}-${version}`, manifestRaw, files, tgz }
}

// Writes tgz and manifest per locale; layout "dir" instead unpacks one folder per pack (test fixtures).
export function buildPacks(options) {
  const opts = {
    localesDir: LOCALES_DIR,
    baselineDir: BASELINE_DIR,
    only: [],
    locales: [],
    layout: 'tgz',
    ...options,
  }
  if (!VERSION.test(opts.version))
    throw new Error('version must look like 1.2.3')
  opts.minLevelrail ??= opts.version.split('-')[0]
  const all = languageDirs(opts.localesDir)
  const codes = opts.locales.length > 0 ? opts.locales : all
  for (const c of codes)
    if (!all.includes(c)) throw new Error(`unknown locale ${c}`)
  mkdirSync(opts.outDir, { recursive: true })
  const built = []
  for (const code of codes) {
    const pack = buildPack(code, opts)
    if (!pack) continue
    if (opts.layout === 'dir') {
      const dir = path.join(opts.outDir, pack.id)
      mkdirSync(dir, { recursive: true })
      writeFileSync(path.join(dir, MANIFEST), pack.manifestRaw)
      for (const f of pack.files) writeFileSync(path.join(dir, f.path), f.data)
    } else {
      writeFileSync(path.join(opts.outDir, `${pack.base}.tgz`), pack.tgz)
      writeFileSync(
        path.join(opts.outDir, `${pack.base}.addon.yaml`),
        pack.manifestRaw,
      )
    }
    built.push({ code, id: pack.id, base: pack.base, files: pack.files.length })
  }
  return built
}

function parseArgs(argv) {
  const opts = {}
  const list = (v) => v.split(',').filter(Boolean)
  for (let i = 0; i < argv.length; i += 2) {
    const [k, v] = [argv[i], argv[i + 1]]
    if (v === undefined) throw new Error(`missing value for ${k}`)
    if (k === '--version') opts.version = v.replace(/^v/, '')
    else if (k === '--out') opts.outDir = path.resolve(v)
    else if (k === '--min-levelrail') opts.minLevelrail = v
    else if (k === '--locales') opts.locales = list(v)
    else if (k === '--only') opts.only = list(v)
    else if (k === '--layout') opts.layout = v
    else throw new Error(`unknown option ${k}`)
  }
  if (!opts.version || !opts.outDir)
    throw new Error(
      'usage: --version <x.y.z> --out <dir> [--locales a,b] [--only ns,ns] [--layout tgz|dir]',
    )
  return opts
}

if (
  process.argv[1] &&
  import.meta.url === pathToFileURL(process.argv[1]).href
) {
  try {
    const built = buildPacks(parseArgs(process.argv.slice(2)))
    for (const b of built)
      process.stdout.write(`${b.base} (${b.files} files)\n`)
  } catch (e) {
    process.stderr.write(`${e.message}\n`)
    process.exit(1)
  }
}

export const scriptDir = path.dirname(fileURLToPath(import.meta.url))

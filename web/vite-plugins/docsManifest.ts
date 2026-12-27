// Builds the /help manifest (titles, headings, README-derived sidebar
// categories) from /docs at build/dev/test time via two virtual modules,
// the same "never commit a generated file" convention this project
// already follows for routeTree.gen.ts. A previous version of this
// feature committed the manifest as a real src/generated/*.ts file;
// that tripped SonarCloud's duplication gate (its ~30 pages' worth of
// repetitive {id, text, level} object literals reads as copy-pasted
// code to a token-based detector), so it's a build artifact instead,
// invisible to source analysis the same way routeTree.gen.ts already is.
import { readFileSync, readdirSync, statSync } from 'node:fs'
import path from 'node:path'
import { fileURLToPath } from 'node:url'
import type { Plugin } from 'vite'
import type {
  DocCategory,
  DocPageMeta,
  DocsManifest,
  ShippedDocPageMeta,
} from '../src/types/docs.js'

const docsDir = path.resolve(
  path.dirname(fileURLToPath(import.meta.url)),
  '../../docs',
)

// Must match web/src/lib/slugify.ts exactly.
function slugify(text: string): string {
  return text
    .toLowerCase()
    .trim()
    .replace(/[`~!@#$%^&*()+={}[\]|\\:;"'<>,.?/]/g, '')
    .replace(/\s+/g, '-')
    .replace(/-+/g, '-')
    .replace(/^-|-$/g, '')
}

const CUSTOM_ID_RE = /\s*\{#([\w-]+)\}\s*$/

function uniqueSlug(text: string, seen: Map<string, number>): string {
  const base = CUSTOM_ID_RE.exec(text)?.[1] ?? slugify(text)
  const count = seen.get(base) ?? 0
  seen.set(base, count + 1)
  return count === 0 ? base : `${base}-${count}`
}

// The loader rebuilds ids from text, so a custom id travels with its heading.
function shipHeadings(headings: DocPageMeta['headings']): [string, 2 | 3][] {
  const seen = new Map<string, number>()
  return headings.map((h) => [
    uniqueSlug(h.text, seen) === h.id ? h.text : `${h.text} {#${h.id}}`,
    h.level,
  ])
}

// Must match web/src/lib/docsPaths.ts exactly.
function filePathToRoutePath(relFile: string): string {
  if (relFile === 'README.md') return '/'
  return `/${relFile.replace(/\.md$/, '')}`
}

// docs/changelog/ is VitePress-templated (Vue <script setup>, v-for,
// $params, @content injection, see docs/changelog/[slug].md), not the
// "plain Markdown, deliberately" every other page here promises
// (docs/README.md). It's built for the separate hosted VitePress site,
// not this in-app viewer, so it's excluded the same way .vitepress/
// itself already is. docs/i18n/ holds translated READMEs and their sync
// notes: they are not pages of the hosted docs site (not in docs.json).
// docs/how-to/ is hosted-site MDX (tabs, steps) that repeats the reference pages.
// Must match the glob exclusions in src/lib/docsContent.ts.
const EXCLUDED_TOP_LEVEL_DIRS = new Set(['changelog', 'how-to', 'i18n'])

function listMarkdownFiles(dir: string, base = ''): string[] {
  const out: string[] = []
  for (const entry of readdirSync(dir)) {
    if (entry.startsWith('.')) continue
    if (!base && EXCLUDED_TOP_LEVEL_DIRS.has(entry)) continue
    const full = path.join(dir, entry)
    const rel = base ? `${base}/${entry}` : entry
    if (statSync(full).isDirectory()) {
      out.push(...listMarkdownFiles(full, rel))
    } else if (entry.endsWith('.md')) {
      out.push(rel)
    }
  }
  return out
}

function stripFrontmatter(text: string): string {
  if (!text.startsWith('---\n') && !text.startsWith('---\r\n')) return text
  const end = text.indexOf('\n---', 4)
  if (end === -1) return text
  const rest = text.slice(end + 4)
  return rest.startsWith('\n') ? rest.slice(1) : rest
}

// How much of a page's plain-text body docsSearch.ts gets to substring-match
// against. A slice, not the full page: the raw markdown per page is loaded
// lazily on open (see src/lib/docsContent.ts), and stuffing full bodies into
// this manifest would reintroduce the eager-load cost that design avoids.
// Raising this to help search on long docs (cli-reference.md etc.) isn't
// a safe constant bump: even 1800 pushed virtual:docs-manifest's chunk
// from 581KB to 709KB, over check-bundle-size.js's 600KB budget. Needs a
// separate search-only chunk, not a bigger cap here.
const BODY_EXCERPT_MAX_CHARS = 1150

function cleanMarkdownLine(line: string): string {
  return line
    .replace(/<\/?[A-Za-z][^>]*>/g, '')
    .replace(/https?:\/\/\S+/g, '')
    .replace(/`([^`]*)`/g, '$1')
    .replace(/!\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
    .replace(/[*_~]{1,3}/g, '')
    .replace(/^\s*[-*+]\s+/, '')
    .replace(/^\s*\d+\.\s+/, '')
    .replace(/^>\s?/, '')
    .replace(/\|/g, ' ')
    .replace(/\s+/g, ' ')
    .trim()
}

function extractBody(lines: string[]): string {
  const parts: string[] = []
  let length = 0
  let inFence = false
  for (const line of lines) {
    if (/^\s*```/.test(line)) {
      inFence = !inFence
      continue
    }
    if (inFence) continue
    if (/^#{1,6}\s+/.test(line)) continue
    if (/^:::/.test(line.trim())) continue
    if (/^(import|export) /.test(line)) continue
    const cleaned = cleanMarkdownLine(line)
    if (!cleaned) continue
    parts.push(cleaned)
    length += cleaned.length + 1
    if (length >= BODY_EXCERPT_MAX_CHARS) break
  }
  return parts.join(' ').slice(0, BODY_EXCERPT_MAX_CHARS)
}

const ACRONYMS = new Set([
  'api',
  'cdn',
  'ci',
  'cli',
  'dns',
  'gpu',
  'http',
  'https',
  'iam',
  'mfa',
  'oidc',
  'saml',
  'scim',
  'sql',
  'ssh',
  'sso',
  'tcp',
  'tls',
  'udp',
  'ui',
  'url',
])

function humanizeFile(relFile: string): string {
  const base = (relFile.split('/').pop() ?? relFile).replace(/\.md$/i, '')
  const words = base
    .split(/[-_]+/)
    .filter(Boolean)
    .map((w) => (ACRONYMS.has(w.toLowerCase()) ? w.toUpperCase() : w))
  const text = words.join(' ')
  return text.charAt(0).toUpperCase() + text.slice(1)
}

function extractPage(relFile: string): DocPageMeta {
  const raw = readFileSync(path.join(docsDir, relFile), 'utf8')
  const body = stripFrontmatter(raw)
  const lines = body.split('\n')
  let title: string | undefined
  const headings: DocPageMeta['headings'] = []
  const seen = new Map<string, number>()
  let inFence = false
  for (const line of lines) {
    // A "# comment" inside a code block is not a heading.
    if (/^\s*```/.test(line)) {
      inFence = !inFence
      continue
    }
    if (inFence) continue
    const h1 = /^#\s+(.+)$/.exec(line)
    if (h1 && !title) {
      title = h1[1]?.trim()
      continue
    }
    const h = /^(#{2,3})\s+(.+)$/.exec(line)
    if (h?.[1] && h[2]) {
      const level = h[1].length as 2 | 3
      const text = h[2].trim()
      headings.push({
        id: uniqueSlug(text, seen),
        text: text.replace(CUSTOM_ID_RE, ''),
        level,
      })
    }
  }
  return {
    file: relFile,
    title: title ?? humanizeFile(relFile),
    headings,
    body: extractBody(lines),
  }
}

function extractCategories(
  readmeText: string,
  pagesByPath: Map<string, DocPageMeta>,
): DocCategory[] {
  const body = stripFrontmatter(readmeText)
  const lines = body.split('\n')
  const categories: DocCategory[] = []
  let current: DocCategory | null = null
  let task: string | undefined
  for (const line of lines) {
    const sub = /^####\s+(.+)$/.exec(line)
    if (sub?.[1]) task = sub[1].trim()
    const heading = /^###\s+(.+)$/.exec(line)
    if (heading?.[1]) {
      current = { name: heading[1].trim(), docs: [] }
      categories.push(current)
      task = undefined
      continue
    }
    if (!current) continue
    const link = /\[([^\]]+)\]\(([^)]+?)\)/.exec(line)
    const target = link?.[2]?.split('#')[0]
    if (!target || /^[a-z]+:/i.test(target)) continue
    // The README links either `foo.md` (GitHub preview) or `/foo` (hosted docs).
    const routePath = target.endsWith('.md')
      ? filePathToRoutePath(path.posix.normalize(target))
      : `/${target.replace(/^\/+/, '')}`
    const page = pagesByPath.get(routePath)
    if (!page) continue
    // README.md's own link text is the bare filename (a GitHub-preview
    // convention), not a human title; the sidebar wants the page's real
    // title (its own H1), not "getting-started.md".
    current.docs.push({ path: routePath, title: page.title, task })
  }
  return categories
}

interface NavNode {
  tab?: string
  group?: string
  pages?: (string | NavNode)[]
  groups?: NavNode[]
}

// The hosted docs site publishes what docs/docs.json lists, so that is the source of truth:
// each listed page maps to "Tab / Group". Pages not listed (internal notes) get no section.
function publishedSections(): Map<string, string> {
  const out = new Map<string, string>()
  try {
    const nav = JSON.parse(
      readFileSync(path.join(docsDir, 'docs.json'), 'utf8'),
    ) as { navigation?: { tabs?: NavNode[] } }
    const walk = (node: NavNode, tab: string, group: string) => {
      const g = node.group ?? group
      for (const g2 of node.groups ?? []) walk(g2, tab, g)
      for (const entry of node.pages ?? []) {
        if (typeof entry === 'string') {
          const route =
            entry === 'index' ? '/' : `/${entry.replace(/^\/+/, '')}`
          if (!out.has(route)) out.set(route, g ? `${tab} / ${g}` : tab)
        } else walk(entry, tab, g)
      }
    }
    for (const t of nav.navigation?.tabs ?? []) walk(t, t.tab ?? '', '')
  } catch {
    // no docs.json: nothing is marked published and search keeps every page
  }
  return out
}

export function buildDocsManifest(): DocsManifest {
  const files = listMarkdownFiles(docsDir).filter((f) => f !== 'index.md')

  const pages: Record<string, DocPageMeta> = {}
  for (const relFile of files) {
    pages[filePathToRoutePath(relFile)] = extractPage(relFile)
  }

  const sections = publishedSections()
  // Published pages come first in docs.json order, so key order is the
  // navigation order the page footer uses for previous and next.
  const ordered: Record<string, DocPageMeta> = {}
  for (const [route, section] of sections) {
    const page = pages[route]
    if (page) {
      page.section = section
      ordered[route] = page
    }
  }
  for (const [route, page] of Object.entries(pages)) {
    if (!(route in ordered)) ordered[route] = page
  }

  const pagesByPath = new Map(Object.entries(pages))
  const readmeText = readFileSync(path.join(docsDir, 'README.md'), 'utf8')
  const categories = extractCategories(readmeText, pagesByPath)

  return { categories, pages: ordered }
}

const MANIFEST_ID = 'virtual:docs-manifest'
const RESOLVED_MANIFEST_ID = `\0${MANIFEST_ID}`
const BODIES_ID = 'virtual:docs-search-bodies'
const RESOLVED_BODIES_ID = `\0${BODIES_ID}`
const PATH_INDEX_ID = 'virtual:docs-path-index'
const RESOLVED_PATH_INDEX_ID = `\0${PATH_INDEX_ID}`

// Registered in both vite.config.ts (build/dev) and vitest.config.ts
// (tests), so every consumer of these two specifiers works identically
// everywhere: HelpLink/AppSidebar import the tiny path-index eagerly,
// while /help's own routes load the full manifest through a dynamic
// import, keeping it out of the always-loaded main bundle.
const MAX_SHARED = 35
const DICT_BASE = 128
const MIN_TOKEN_USES = 3

// Sorted paths stored as shared-prefix length plus a tail whose repeated words
// become one char each, so the eager chunk grows slowly with the docs.
export function encodePathIndex(paths: string[]): string {
  let prev = ''
  const rows = [...paths].sort().map((p) => {
    let n = 0
    while (
      n < MAX_SHARED &&
      n < prev.length &&
      n < p.length &&
      prev[n] === p[n]
    )
      n++
    prev = p
    return { n, tail: p.slice(n) }
  })
  const uses = new Map<string, number>()
  for (const r of rows) {
    for (const w of r.tail.split(/(?=[/-])/))
      uses.set(w, (uses.get(w) ?? 0) + 1)
  }
  const dict = [...uses]
    .filter(([w, c]) => w.length > 2 && c >= MIN_TOKEN_USES)
    .sort((x, y) => y[1] * y[0].length - x[1] * x[0].length)
    .map(([w]) => w)
  const code = new Map(
    dict.map((w, i) => [w, String.fromCharCode(DICT_BASE + i)]),
  )
  const lines = rows.map(
    (r) =>
      r.n.toString(36) +
      r.tail
        .split(/(?=[/-])/)
        .map((w) => code.get(w) ?? w)
        .join(''),
  )
  const d = JSON.stringify(dict)
  const body = JSON.stringify(lines.join('\n'))
  return `const d=${d};let p='';export default new Set(${body}.split('\\n').map((l)=>(p=p.slice(0,parseInt(l[0],36))+l.slice(1).replace(/[\\u0080-\\uffff]/g,(c)=>d[c.charCodeAt(0)-${DICT_BASE}]))))`
}

const BODY_DICT_BASE = 0x100
const BODY_DICT_END = 0xd7ff
const BODY_MIN_USES = 3

// Repeated words become one char each so the lazy search chunk shrinks; text
// is kept verbatim (no case or stop-word changes), so search results are identical.
export function encodeSearchBodies(bodies: Record<string, string>): string {
  const texts = Object.values(bodies)
  let limit = BODY_DICT_END
  for (const t of texts) {
    for (const ch of t) {
      const c = ch.codePointAt(0) ?? 0
      if (c >= BODY_DICT_BASE && c < limit) limit = c
    }
  }
  const uses = new Map<string, number>()
  for (const t of texts) {
    for (const w of t.match(/[A-Za-z]+/g) ?? []) {
      uses.set(w, (uses.get(w) ?? 0) + 1)
    }
  }
  const dict = [...uses]
    .filter(([w, c]) => w.length > 3 && c >= BODY_MIN_USES)
    .sort((x, y) => y[1] * (y[0].length - 2) - x[1] * (x[0].length - 2))
    .slice(0, limit - BODY_DICT_BASE)
    .map(([w]) => w)
  const code = new Map(
    dict.map((w, i) => [w, String.fromCharCode(BODY_DICT_BASE + i)]),
  )
  const enc: Record<string, string> = {}
  for (const [k, t] of Object.entries(bodies)) {
    enc[k] = t.replace(/[A-Za-z]+/g, (w) => code.get(w) ?? w)
  }
  const d = JSON.stringify(dict)
  return `const d=${d};const b=${JSON.stringify(enc)};for(const k in b)b[k]=b[k].replace(/[\u0100-\ud7ff]/g,(c)=>d[c.charCodeAt(0)-${BODY_DICT_BASE}]??c);export default b`
}

export function docsManifestPlugin(): Plugin {
  return {
    name: 'docs-manifest',
    resolveId(id) {
      if (id === MANIFEST_ID) return RESOLVED_MANIFEST_ID
      if (id === BODIES_ID) return RESOLVED_BODIES_ID
      if (id === PATH_INDEX_ID) return RESOLVED_PATH_INDEX_ID
      return undefined
    },
    load(id) {
      if (id === RESOLVED_MANIFEST_ID) {
        // Bodies live in virtual:docs-search-bodies so this eager chunk stays small.
        const { categories, pages } = buildDocsManifest()
        // Headings ship as [text, level]; the loader rebuilds ids with the shared uniqueSlug.
        const slim: Record<string, ShippedDocPageMeta> = {}
        for (const [route, page] of Object.entries(pages)) {
          slim[route] = {
            ...page,
            body: undefined,
            headings: shipHeadings(page.headings),
          }
        }
        return `export default ${JSON.stringify({ categories, pages: slim })}`
      }
      if (id === RESOLVED_BODIES_ID) {
        const bodies: Record<string, string> = {}
        for (const [route, page] of Object.entries(buildDocsManifest().pages)) {
          if (page.body) bodies[route] = page.body
        }
        return encodeSearchBodies(bodies)
      }
      if (id === RESOLVED_PATH_INDEX_ID) {
        const manifest = buildDocsManifest()
        return encodePathIndex(Object.keys(manifest.pages))
      }
      return undefined
    },
  }
}

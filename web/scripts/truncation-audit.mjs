// Classifies every clipped-text class in web/src (non test files). Dev tool, not shipped.
import { readdirSync, readFileSync, statSync, writeFileSync } from 'node:fs'
import { join, relative } from 'node:path'

const ROOT = new URL('../src', import.meta.url).pathname
const CLIP = /(?<![\w-])(truncate|line-clamp-\d+|text-ellipsis)(?![\w-])/g
const SKIP = /\.test\.|\.gen\.|\.d\.ts$|\/locales\//

export function walk(dir, out = []) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name)
    if (statSync(p).isDirectory()) walk(p, out)
    else if (/\.(tsx|ts)$/.test(name) && !SKIP.test(p)) out.push(p)
  }
  return out
}

function lineOf(src, idx) {
  return src.slice(0, idx).split('\n').length
}

// Returns {tag, open, children} for the JSX element whose attributes hold idx.
export function element(src, idx) {
  const start = src.lastIndexOf('<', idx)
  if (start < 0) return null
  const m = /^<([A-Za-z][\w.]*)/.exec(src.slice(start))
  if (!m) return null
  let depth = 0
  let end = -1
  for (let i = start; i < src.length; i++) {
    const c = src[i]
    if (c === '{') depth++
    else if (c === '}') depth--
    else if (c === '>' && depth === 0 && src[i - 1] !== '=') {
      end = i
      break
    }
  }
  if (end < 0) return null
  const open = src.slice(start, end + 1)
  if (open.endsWith('/>')) return { tag: m[1], open, children: '' }
  const close = src.indexOf(`</${m[1]}>`, end)
  const children = close < 0 ? '' : src.slice(end + 1, close)
  return { tag: m[1], open, children }
}

export function classify(file, src, idx) {
  const el = element(src, idx)
  const near = src.slice(Math.max(0, idx - 400), idx + 400)
  if (!el) {
    return /title=|Tooltip|TruncatedText/.test(near)
      ? ['A', 'near-reveal']
      : ['C', 'class-constant']
  }
  if (el.tag === 'TruncatedText' || /TruncatedText/.test(el.open))
    return ['A', 'truncated-text']
  if (/\btitle=|aria-label=/.test(el.open)) return ['A', 'title-attr']
  if (/Tooltip/.test(el.tag)) return ['A', 'tooltip']
  const before = src.slice(Math.max(0, src.lastIndexOf('<', idx) - 200), idx)
  if (/<TooltipTrigger[^>]*$/.test(before) || /render=\{\s*$/.test(before))
    return ['A', 'tooltip']
  if (
    el.children.includes('TruncatedText') ||
    el.children.includes('ClipReveal')
  )
    return ['A', 'wraps-truncated-text']
  const text = el.children.replace(/<[^>]*>/g, ' ')
  const exprs = [...text.matchAll(/\{([^{}]*(?:\{[^{}]*\}[^{}]*)*)\}/g)].map(
    (x) => x[1],
  )
  if (exprs.length === 0) {
    return /\S/.test(text) ? ['B', 'static-text'] : ['B', 'container-or-icon']
  }
  if (exprs.every((e) => /^\s*t\(\s*['"`][\w.:-]+['"`]\s*\)\s*$/.test(e)))
    return ['B', 'fixed-i18n-label']
  return ['C', 'data-value']
}

export function scan() {
  const rows = []
  for (const f of walk(ROOT)) {
    const src = readFileSync(f, 'utf8')
    for (const m of src.matchAll(CLIP)) {
      const [cls, reason] = classify(f, src, m.index)
      rows.push({
        file: relative(ROOT, f),
        line: lineOf(src, m.index),
        cls,
        reason,
        token: m[1],
      })
    }
  }
  return rows
}

if (process.argv[1] === new URL(import.meta.url).pathname) {
  const rows = scan()
  const byDir = {}
  for (const r of rows) {
    const d = r.file.split('/').slice(0, 2).join('/')
    byDir[d] ??= { A: 0, B: 0, C: 0 }
    byDir[d][r.cls]++
  }
  const out = process.argv[2]
  if (out)
    writeFileSync(
      out,
      rows.map((r) => `${r.cls}\t${r.reason}\t${r.file}:${r.line}`).join('\n'),
    )
  const tot = { A: 0, B: 0, C: 0 }
  for (const r of rows) tot[r.cls]++
  console.log('TOTAL', JSON.stringify(tot))
  const top = Object.entries(byDir)
    .filter(([, v]) => v.C)
    .sort((a, b) => b[1].C - a[1].C)
    .slice(0, 25)
  for (const [d, v] of top) console.log(`${d}\tA${v.A} B${v.B} C${v.C}`)
}

// `node scripts/truncation-audit.mjs --allowlist` regenerates the guard list.
if (process.argv[2] === '--allowlist') {
  const per = {}
  for (const r of scan()) {
    per[r.file] ??= { n: 0, c: 0, b: 0 }
    per[r.file].n++
    if (r.cls === 'C') per[r.file].c++
    if (r.cls === 'B') per[r.file].b++
  }
  const lines = Object.keys(per)
    .sort()
    .map((f) => {
      const p = per[f]
      const reason = p.c ? 'pending-wrap' : p.b ? 'static-label' : 'revealable'
      return `  '${f}': { max: ${p.n}, reason: '${reason}' },`
    })
  const body = `// Files allowed to clip text. A new clip class needs a reveal (TruncatedText)
// or an entry here with a reason: revealable (title or tooltip), static-label
// (fixed i18n string), pending-wrap (data value still to wrap). Regenerate with
// scripts/truncation-audit.mjs --allowlist.
export type TruncationReason = 'revealable' | 'static-label' | 'pending-wrap'

export const TRUNCATION_ALLOWLIST: Record<
  string,
  { max: number; reason: TruncationReason }
> = {
${lines.join('\n')}
}
`
  writeFileSync(
    new URL('../src/components/ui/truncationAllowlist.ts', import.meta.url)
      .pathname,
    body,
  )
}

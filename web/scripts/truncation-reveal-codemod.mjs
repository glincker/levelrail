// Moves native title attributes on clipped elements to ClipReveal, so
// keyboard focus and long press reveal the text too. Idempotent.
// With --wrap it also wraps plain single-expression clipped text in TruncatedText.
// Usage: node scripts/truncation-reveal-codemod.mjs [--dry] [--wrap]
import { readFileSync, writeFileSync } from 'node:fs'
import { relative } from 'node:path'
import { walk, element } from './truncation-audit.mjs'

const ROOT = new URL('../src', import.meta.url).pathname
const CLIP = /(?<![\w-])(truncate|line-clamp-\d+|text-ellipsis)(?![\w-])/
const dry = process.argv.includes('--dry')
const wrap = process.argv.includes('--wrap')
const WRAP_TAGS = /^(span|p|code|div|small|h[1-6])$/
const STRINGY =
  /^[A-Za-z_]\w*(\.[A-Za-z_]\w*)*\.(name|id|title|label|path|image|host|domain|slug|hostname|email|key|version|url|message|description|summary|status|type|repo|branch|tag|username|address|ip)$/
const BOXY = /(min-w-0|flex-1|\bblock\b|max-w-|(^|\s)w-|basis-)/
const TEXT_EXPR =
  /^\{\s*(t\([^{}()]*\)|`[^`{}]*(\$\{[^{}]*\}[^`{}]*)*`|[A-Za-z_][\w.]*)\s*\}$/

function wrapPass(src) {
  let out = src
  let n = 0
  let from = 0
  for (;;) {
    const m = CLIP.exec(out.slice(from))
    if (!m) break
    const idx = from + m.index
    from = idx + m[0].length
    const el = element(out, idx)
    const range = openTagRange(out, idx)
    if (!el || !range || !WRAP_TAGS.test(el.tag) || el.open.endsWith('/>'))
      continue
    const kids = el.children.trim()
    const em = TEXT_EXPR.exec(kids)
    if (!em) continue
    const expr = em[1]
    if (!/^t\(|^`/.test(expr) && !STRINGY.test(expr)) continue
    const cm = /^<\w+\s+className="([^"]*)"\s*>$/.exec(
      el.open.replace(/\s+/g, ' '),
    )
    if (!cm || !BOXY.test(cm[1])) continue
    const cls = cm[1]
      .split(/\s+/)
      .filter((c) => c !== 'truncate' && c !== 'block')
      .join(' ')
    const closeAt = out.indexOf(`</${el.tag}>`, range[1])
    const as = el.tag === 'span' ? '' : ` as="${el.tag}"`
    const rep = `<TruncatedText${as} text={${expr}}${cls ? ` className="${cls}"` : ''} />`
    out = out.slice(0, range[0]) + rep + out.slice(closeAt + el.tag.length + 3)
    from = range[0] + rep.length
    n++
  }
  if (n && !out.includes("ui/TruncatedText'")) {
    const imp =
      "import { TruncatedText } from '@/components/ui/TruncatedText'\n"
    const lastImport = [...out.matchAll(/^import [^;]*?from '[^']+'\n/gm)].pop()
    const at = lastImport ? lastImport.index + lastImport[0].length : 0
    out = out.slice(0, at) + imp + out.slice(at)
  }
  return { out, n }
}

function openTagRange(src, idx) {
  const start = src.lastIndexOf('<', idx)
  let depth = 0
  for (let i = start; i < src.length; i++) {
    const c = src[i]
    if (c === '{') depth++
    else if (c === '}') depth--
    else if (c === '>' && depth === 0 && src[i - 1] !== '=')
      return [start, i + 1]
  }
  return null
}

function transform(src) {
  let out = src
  let n = 0
  let from = 0
  for (;;) {
    const m = CLIP.exec(out.slice(from))
    if (!m) break
    const idx = from + m.index
    from = idx + m[0].length
    const el = element(out, idx)
    const range = openTagRange(out, idx)
    if (!el || !range || /^Tooltip/.test(el.tag) || el.open.endsWith('/>'))
      continue
    if (
      el.children.includes('ClipReveal') ||
      el.children.includes('TruncatedText')
    )
      continue
    const open = out.slice(range[0], range[1])
    const tm = /\s+title=(\{[^{}]*\}|"[^"]*")/.exec(open)
    if (!tm) continue
    const val = tm[1].startsWith('{')
      ? tm[1]
      : `{${JSON.stringify(tm[1].slice(1, -1))}}`
    const newOpen = open.replace(tm[0], '')
    out =
      out.slice(0, range[0]) +
      newOpen +
      `<ClipReveal text=${val} />` +
      out.slice(range[1])
    from = range[0] + newOpen.length
    n++
  }
  if (n && !out.includes("ui/ClipReveal'")) {
    const imp = "import { ClipReveal } from '@/components/ui/ClipReveal'\n"
    const lastImport = [...out.matchAll(/^import [^;]*?from '[^']+'\n/gm)].pop()
    const at = lastImport ? lastImport.index + lastImport[0].length : 0
    out = out.slice(0, at) + imp + out.slice(at)
  }
  return { out, n }
}

let total = 0
for (const f of walk(ROOT)) {
  if (
    /components\/(ui|nodeProviders|providerHub)\/|\/dev\/|\/queries\//.test(f)
  )
    continue
  const src = readFileSync(f, 'utf8')
  const r1 = transform(src)
  const r2 = wrap ? wrapPass(r1.out) : { out: r1.out, n: 0 }
  const out = r2.out
  const n = r1.n + r2.n
  if (!n) continue
  total += n
  console.log(`${relative(ROOT, f)}\t${n}`)
  if (!dry) writeFileSync(f, out)
}
console.log(`TOTAL ${total}${dry ? ' (dry)' : ''}`)

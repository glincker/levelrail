import i18next from 'i18next'
import type { TokenizerAndRendererExtension, Tokens } from 'marked'
import { escapeHtml } from './vitepressContainers'
import type { ResolvedDocLink } from './docsLinks'

// Mintlify JSX tags (<Note>, <Steps>, <Tabs>, <Card> ...) as a marked block
// extension. Children are lexed as markdown, attributes follow a strict
// grammar and every dynamic string is escaped, so docs content never gets a
// raw-HTML path through here.

export interface MintlifyContext {
  resolve(href: string): ResolvedDocLink
  nextId(): number
}

interface MintlifyToken extends Tokens.Generic {
  type: 'mintlify'
  tag: string
  attrs: Record<string, string>
}

const TAGS = [
  'Note',
  'Tip',
  'Warning',
  'Info',
  'Steps',
  'Step',
  'Tabs',
  'Tab',
  'CodeGroup',
  'Accordion',
  'AccordionGroup',
  'Card',
  'CardGroup',
]

const ATTR = String.raw`\s+[A-Za-z][\w-]*(?:\s*=\s*(?:"[^"]*"|'[^']*'|\{[^{}]*\}))?`
const OPEN_RE = new RegExp(`^<(${TAGS.join('|')})((?:${ATTR})*)\\s*(/?)>`)
const ATTR_PAIR_RE =
  /([A-Za-z][\w-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|\{\s*(?:"([^"]*)"|'([^']*)'|([^{}]*?))\s*\}))?/g

function parseAttrs(raw: string): Record<string, string> {
  const out: Record<string, string> = {}
  for (const m of raw.matchAll(ATTR_PAIR_RE)) {
    out[m[1] as string] = m[2] ?? m[3] ?? m[4] ?? m[5] ?? m[6] ?? 'true'
  }
  return out
}

function findClose(
  src: string,
  tag: string,
  from: number,
): { start: number; end: number } | null {
  const re = new RegExp(`<(/?)${tag}(?:\\s[^>]*?)?(/?)>`, 'g')
  re.lastIndex = from
  let depth = 1
  for (let m = re.exec(src); m; m = re.exec(src)) {
    if (m[1]) {
      depth -= 1
      if (depth === 0) return { start: m.index, end: re.lastIndex }
    } else if (!m[2]) {
      depth += 1
    }
  }
  return null
}

export interface FenceInfo {
  lang: string
  title: string
  meta: string
}

// "bash title=\"x\"" or Mintlify's "bash Label" fence info string.
export function parseFenceInfo(info: string): FenceInfo {
  const trimmed = (info ?? '').trim()
  const lang = /^\S*/.exec(trimmed)?.[0] ?? ''
  let rest = trimmed.slice(lang.length)
  let title = ''
  rest = rest.replace(/title=(?:"([^"]*)"|'([^']*)')/, (_m, a, b) => {
    title = (a ?? b ?? '') as string
    return ''
  })
  return { lang, title, meta: rest.trim() }
}

export function renderFence(
  code: string,
  info: FenceInfo,
  withHead: boolean,
): string {
  const cls = info.lang ? ` class="language-${escapeHtml(info.lang)}"` : ''
  const pre = `<pre><code${cls}>${escapeHtml(code)}</code></pre>`
  if (!withHead || (!info.title && !info.lang)) return pre
  const title = info.title
    ? `<span class="docs-code-title">${escapeHtml(info.title)}</span>`
    : '<span></span>'
  const lang = info.lang
    ? `<span class="docs-code-lang">${escapeHtml(info.lang)}</span>`
    : ''
  return `<figure class="docs-code not-prose"><figcaption class="docs-code-head">${title}${lang}</figcaption>${pre}</figure>`
}

function icon(name: string): string {
  return `<span class="docs-icon" data-docs-icon="${name}" aria-hidden="true"></span>`
}

function calloutLabel(kind: string): string {
  switch (kind) {
    case 'tip':
      return i18next.t('callout.tip', { ns: 'help', defaultValue: 'Tip' })
    case 'warning':
      return i18next.t('callout.warning', {
        ns: 'help',
        defaultValue: 'Warning',
      })
    case 'info':
      return i18next.t('callout.info', { ns: 'help', defaultValue: 'Info' })
    default:
      return i18next.t('callout.note', { ns: 'help', defaultValue: 'Note' })
  }
}

function renderCallout(kind: string, inner: string): string {
  return `<div class="docs-callout" data-kind="${kind}" role="note" aria-label="${escapeHtml(calloutLabel(kind))}">${icon(kind)}<div class="docs-callout-body">${inner}</div></div>`
}

interface TabItem {
  label: string
  html: string
}

function renderTabs(items: TabItem[], id: number): string {
  if (items.length === 0) return ''
  const tabs = items
    .map((item, i) => {
      const sel = i === 0
      return `<button type="button" role="tab" class="docs-tab" id="docs-tab-${id}-${i}" aria-controls="docs-panel-${id}-${i}" aria-selected="${sel}" tabindex="${sel ? 0 : -1}">${escapeHtml(item.label)}</button>`
    })
    .join('')
  const panels = items
    .map(
      (item, i) =>
        `<div role="tabpanel" class="docs-tabpanel" id="docs-panel-${id}-${i}" aria-labelledby="docs-tab-${id}-${i}" tabindex="0"${i === 0 ? '' : ' hidden'}>${item.html}</div>`,
    )
    .join('')
  return `<div class="docs-tabs"><div class="docs-tablist" role="tablist">${tabs}</div>${panels}</div>`
}

function renderCard(
  token: MintlifyToken,
  inner: string,
  ctx: MintlifyContext,
): string {
  const title = token.attrs.title ?? ''
  const href = token.attrs.href
  let head = escapeHtml(title)
  let extra = ''
  if (href) {
    const resolved = ctx.resolve(href)
    if (resolved.linkable) {
      const attrs = resolved.external
        ? ' target="_blank" rel="noreferrer"'
        : resolved.href.startsWith('#')
          ? ''
          : ' data-internal-doc="true"'
      head = `<a class="docs-card-link" href="${escapeHtml(resolved.href)}"${attrs}>${escapeHtml(title)}</a>`
      extra = icon(resolved.external ? 'external' : 'arrow')
    }
  }
  const body = inner.trim() ? `<div class="docs-card-body">${inner}</div>` : ''
  return `<div class="docs-card"><p class="docs-card-title">${head}${extra}</p>${body}</div>`
}

function childrenOf(token: MintlifyToken, tag: string): MintlifyToken[] {
  return (token.tokens ?? []).filter(
    (t): t is MintlifyToken =>
      t.type === 'mintlify' && (t as MintlifyToken).tag === tag,
  )
}

export function createMintlifyExtension(
  getContext: () => MintlifyContext,
): TokenizerAndRendererExtension {
  return {
    name: 'mintlify',
    level: 'block',
    tokenizer(src) {
      const open = OPEN_RE.exec(src)
      if (!open) return undefined
      const tag = open[1] as string
      const attrs = parseAttrs(open[2] ?? '')
      let content = ''
      let end = open[0].length
      if (!open[3]) {
        const close = findClose(src, tag, end)
        if (!close) return undefined
        content = src.slice(end, close.start)
        end = close.end
      }
      end += /^[ \t]*\n*/.exec(src.slice(end))?.[0].length ?? 0
      const token: MintlifyToken = {
        type: 'mintlify',
        raw: src.slice(0, end),
        tag,
        attrs,
        tokens: [],
      }
      this.lexer.blockTokens(content.replace(/^\n+|\s+$/g, ''), token.tokens)
      return token
    },
    renderer(generic) {
      const token = generic as MintlifyToken
      const ctx = getContext()
      const render = (tokens: Tokens.Generic[]) => this.parser.parse(tokens)
      const inner = render(token.tokens ?? [])
      const title = token.attrs.title ?? ''
      switch (token.tag) {
        case 'Note':
          return renderCallout('note', inner)
        case 'Tip':
          return renderCallout('tip', inner)
        case 'Warning':
          return renderCallout('warning', inner)
        case 'Info':
          return renderCallout('info', inner)
        case 'Steps':
          return `<div class="docs-steps" role="list">${inner}</div>`
        case 'Step':
          return `<div class="docs-step" role="listitem">${title ? `<p class="docs-step-title">${escapeHtml(title)}</p>` : ''}<div class="docs-step-body">${inner}</div></div>`
        case 'Tabs': {
          const id = ctx.nextId()
          return renderTabs(
            childrenOf(token, 'Tab').map((tab, i) => ({
              label: tab.attrs.title || `Tab ${i + 1}`,
              html: render(tab.tokens ?? []),
            })),
            id,
          )
        }
        case 'Tab':
          return `<div class="docs-tabpanel">${inner}</div>`
        case 'CodeGroup': {
          const id = ctx.nextId()
          const blocks = (token.tokens ?? []).filter(
            (t): t is Tokens.Code => t.type === 'code',
          )
          if (blocks.length === 0) return inner
          return renderTabs(
            blocks.map((b, i) => {
              const info = parseFenceInfo(b.lang ?? '')
              return {
                label: info.title || info.meta || info.lang || `Code ${i + 1}`,
                html: renderFence(b.text, info, false),
              }
            }),
            id,
          )
        }
        case 'Accordion': {
          const id = token.attrs.id ?? ''
          const open =
            token.attrs.defaultOpen === 'true' ||
            (id !== '' && globalThis.location?.hash === `#${id}`)
          const idAttr = id ? ` id="${escapeHtml(id)}"` : ''
          return `<details class="docs-accordion"${idAttr}${open ? ' open' : ''}><summary class="docs-accordion-head">${icon('chevron')}<span>${escapeHtml(title)}</span></summary><div class="docs-accordion-body">${inner}</div></details>`
        }
        case 'AccordionGroup':
          return `<div class="docs-accordions">${inner}</div>`
        case 'Card':
          return renderCard(token, inner, ctx)
        case 'CardGroup': {
          const cols = Number(token.attrs.cols)
          const n = cols >= 1 && cols <= 4 ? cols : 2
          return `<div class="docs-cards" data-cols="${n}">${inner}</div>`
        }
        default:
          return inner
      }
    },
  }
}

const SAFE_TAGS = new Set([
  'a',
  'b',
  'br',
  'code',
  'details',
  'div',
  'em',
  'i',
  'img',
  'kbd',
  'p',
  'picture',
  'source',
  'span',
  'strong',
  'sub',
  'summary',
  'sup',
])
const VOID_TAGS = new Set(['br', 'img', 'source'])
const SAFE_ATTRS = new Set([
  'alt',
  'class',
  'height',
  'href',
  'loading',
  'media',
  'src',
  'srcset',
  'title',
  'width',
])
const TAG_RE = /<(\/?)([A-Za-z][A-Za-z0-9-]*)((?:\s[^<>]*?)?)\s*\/?>/g
const HTML_ATTR_RE =
  /([A-Za-z_:][\w:.-]*)(?:\s*=\s*(?:"([^"]*)"|'([^']*)'|([^\s"'>]+)))?/g

function safeUrl(value: string): boolean {
  return !/^\s*(?:javascript|data|vbscript):/i.test(value)
}

function cleanAttrs(raw: string): string {
  let out = ''
  for (const m of raw.matchAll(HTML_ATTR_RE)) {
    const name = (m[1] as string).toLowerCase()
    const value = m[2] ?? m[3] ?? m[4] ?? ''
    if (!SAFE_ATTRS.has(name)) continue
    if ((name === 'href' || name === 'src') && !safeUrl(value)) continue
    out += ` ${name}="${escapeHtml(value)}"`
  }
  return out
}

// Raw HTML in docs is limited to a small allowlist with allowlisted
// attributes; any other tag (JSX components, script, iframe, ...) is dropped
// and the surrounding text stays, escaped, as plain text.
export function sanitizeDocsHtml(raw: string): string {
  const text = raw.replace(/<!--[\s\S]*?-->/g, '')
  let out = ''
  let last = 0
  const esc = (s: string) => s.replace(/</g, '&lt;').replace(/>/g, '&gt;')
  for (const m of text.matchAll(TAG_RE)) {
    out += esc(text.slice(last, m.index))
    last = m.index + m[0].length
    const name = (m[2] as string).toLowerCase()
    if (name !== m[2] || !SAFE_TAGS.has(name)) continue
    if (m[1]) {
      if (!VOID_TAGS.has(name)) out += `</${name}>`
      continue
    }
    const attrs = cleanAttrs(m[3] ?? '')
    out += `<${name}${attrs}${name === 'a' ? ' rel="noreferrer"' : ''}>`
  }
  return out + esc(text.slice(last))
}

// ref: 1fa3f977af1c

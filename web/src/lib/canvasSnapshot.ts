const SVG_NS = 'http://www.w3.org/2000/svg'
const XHTML_NS = 'http://www.w3.org/1999/xhtml'

export type SnapshotSize = { width: number; height: number }

// Only visual and layout properties are copied: dumping every computed
// property made the file about 21 MB. Theme colors still come through.
const KEEP_PROP =
  /^(color|background-color|border|opacity|fill|stroke|transform|display|position|width|height|padding|margin|gap|row-gap|column-gap|flex|align-|justify-|box-shadow|min-width|max-width|min-height|max-height|inset|-webkit-line-clamp|-webkit-box-orient|word-break|overflow-wrap|text-overflow|text-align|text-transform|text-decoration|white-space|overflow|font|line-height|letter-spacing|box-sizing|top|right|bottom|left|z-index|visibility)/
// Properties that inherit: equal to the parent's value means the clone gets it anyway.
const INHERITED =
  /^(color|fill|stroke|font|line-height|letter-spacing|white-space|text-align|text-transform|visibility)/
// Initial values for the rest: skipping them keeps the style attribute short.
const INITIAL = new Set([
  '0px',
  '0px 0px',
  'none',
  'normal',
  'rgba(0, 0, 0, 0)',
  'static',
  'visible',
  'auto',
  'clip',
  'row',
  'nowrap',
  'content-box',
])

// Zero and none are meaningful for these: a flex item with min-width 0 must
// still shrink in the clone, an inset of 0 pins a chip to its corner, and a
// border-width of 0 keeps a solid style from falling back to medium.
const KEEP_ZERO = /^(min-|max-|inset|border-.*-width)/

function isSingleLineText(el: HTMLElement, computed: CSSStyleDeclaration) {
  const hasText = Array.from(el.childNodes).some(
    (n) => n.nodeType === Node.TEXT_NODE && (n.textContent ?? '').trim() !== '',
  )
  if (!hasText || computed.whiteSpace === 'pre-wrap') return false
  const size = Number.parseFloat(computed.fontSize) || 0
  const line = Number.parseFloat(computed.lineHeight) || size * 1.5
  return line > 0 && el.getBoundingClientRect().height <= line * 1.5
}

function elementStyle(source: Element, parent: CSSStyleDeclaration | null) {
  const computed = getComputedStyle(source)
  const parts: string[] = []
  for (let i = 0; i < computed.length; i += 1) {
    const prop = computed.item(i)
    if (!KEEP_PROP.test(prop)) continue
    const value = computed.getPropertyValue(prop)
    if (value === '') continue
    if (INHERITED.test(prop)) {
      if (parent && parent.getPropertyValue(prop) === value) continue
    } else if (
      prop !== 'display' &&
      prop !== 'opacity' &&
      !(KEEP_ZERO.test(prop) && value === '0px') &&
      INITIAL.has(value)
    ) {
      continue
    }
    parts.push(`${prop}:${value}`)
  }
  // A card name that fits on screen must not get an ellipsis once the
  // fallback font changes its width.
  if (
    computed.textOverflow === 'ellipsis' &&
    source instanceof HTMLElement &&
    source.scrollWidth <= source.clientWidth
  ) {
    parts.push('text-overflow:clip', 'overflow:visible', 'flex-shrink:0')
  }
  // Fallback fonts are wider, so a name that sat on one line must not wrap
  // over the status text beside it.
  if (source instanceof HTMLElement && isSingleLineText(source, computed)) {
    parts.push('white-space:nowrap')
  }
  // Focus rings are outlines or ring shadows on the live page, never wanted in a file.
  parts.push('outline:none')
  return { parts, computed }
}

// Computed styles are copied so the file keeps the current theme (light, dark,
// OLED) without the app stylesheet or its CSS variables.
function inlineComputedStyles(
  source: Element,
  clone: Element,
  parent: CSSStyleDeclaration | null = null,
): void {
  if (!(source instanceof HTMLElement || source instanceof SVGElement)) return
  const { parts, computed } = elementStyle(source, parent)
  clone.setAttribute('style', parts.join(';'))
  clone.removeAttribute('class')
  const srcKids = Array.from(source.children)
  const cloneKids = Array.from(clone.children)
  srcKids.forEach((child, i) => {
    const twin = cloneKids[i]
    if (twin) inlineComputedStyles(child, twin, computed)
  })
}

function isOpaque(color: string): boolean {
  if (!color || color === 'transparent') return false
  const legacy = /^rgba?\(([^)]*)\)$/.exec(color)
  if (legacy) {
    const alpha = legacy[1]?.split(/[,\s/]+/).filter(Boolean)[3]
    return alpha === undefined || Number.parseFloat(alpha) >= 1
  }
  const slash = /\/\s*([\d.]+)(%?)\s*\)$/.exec(color)
  if (!slash) return true
  const alpha = Number.parseFloat(slash[1] ?? '1') / (slash[2] ? 100 : 1)
  return alpha >= 1
}

// A translucent layer would show the page behind it, so walk up to the first
// fully opaque color and fall back to the page itself.
function backdropColor(el: Element): string {
  for (let node: Element | null = el; node; node = node.parentElement) {
    const bg = getComputedStyle(node).backgroundColor
    if (isOpaque(bg)) return bg
    if (node === document.body) break
  }
  return getComputedStyle(document.body).backgroundColor || 'transparent'
}

const FONT_MAX_BYTES = Number(
  import.meta.env.VITE_SNAPSHOT_FONT_MAX_BYTES ?? 400000,
)

function fontFaceRules(): CSSFontFaceRule[] {
  const rules: CSSFontFaceRule[] = []
  for (const sheet of Array.from(document.styleSheets)) {
    try {
      for (const rule of Array.from(sheet.cssRules)) {
        if (rule instanceof CSSFontFaceRule) rules.push(rule)
      }
    } catch {
      // Cross origin sheets are unreadable, so their fonts are skipped.
    }
  }
  return rules
}

// Embeds same-origin font faces the layer uses, up to a total size budget, so
// text keeps its on-screen width; the font-family stack covers the rest.
async function fontStyleCss(layer: Element, origin: string): Promise<string> {
  const used = new Set<string>()
  for (const el of [layer, ...Array.from(layer.querySelectorAll('*'))]) {
    for (const f of getComputedStyle(el).fontFamily.split(',')) {
      used.add(f.trim().replace(/^["']|["']$/g, ''))
    }
  }
  let budget = FONT_MAX_BYTES
  const out: string[] = []
  for (const rule of fontFaceRules()) {
    const family = rule.style
      .getPropertyValue('font-family')
      .replace(/^["']|["']$/g, '')
    const src = /url\(["']?([^"')]+)["']?\)/.exec(
      rule.style.getPropertyValue('src'),
    )
    if (!used.has(family) || !src?.[1]) continue
    try {
      const url = new URL(src[1], rule.parentStyleSheet?.href ?? origin)
      if (url.origin !== origin) continue
      const res = await fetch(url.href)
      if (!res.ok) continue
      const blob = await res.blob()
      if (blob.size > budget) continue
      budget -= blob.size
      const data = await blobToDataUrl(blob)
      out.push(rule.cssText.replace(/url\([^)]*\)/, `url("${data}")`))
    } catch {
      continue
    }
  }
  return out.join('\n')
}

function blobToDataUrl(blob: Blob): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () =>
      resolve(typeof reader.result === 'string' ? reader.result : '')
    reader.onerror = () => reject(new Error('read failed'))
    reader.readAsDataURL(blob)
  })
}

// Only same-origin images are embedded: others would taint the PNG canvas, so
// they are dropped without noise.
async function inlineImages(clone: Element, origin: string): Promise<void> {
  const images = Array.from(clone.querySelectorAll('img'))
  await Promise.all(
    images.map(async (img) => {
      try {
        const url = new URL(img.getAttribute('src') ?? '', origin)
        if (url.protocol === 'data:') return
        if (url.origin !== origin) throw new Error('cross origin')
        const res = await fetch(url.href)
        if (!res.ok) throw new Error('fetch failed')
        img.setAttribute('src', await blobToDataUrl(await res.blob()))
      } catch {
        img.remove()
      }
    }),
  )
}

export async function buildSnapshotSvg(
  layer: HTMLElement,
  size: SnapshotSize,
  origin: string = window.location.origin,
): Promise<string> {
  const clone = layer.cloneNode(true) as HTMLElement
  inlineComputedStyles(layer, clone)
  await inlineImages(clone, origin)
  const fonts = await fontStyleCss(layer, origin)
  if (fonts) {
    const style = document.createElement('style')
    style.textContent = fonts
    clone.prepend(style)
  }
  clone.setAttribute('xmlns', XHTML_NS)
  clone.setAttribute(
    'style',
    `${clone.getAttribute('style') ?? ''};background-color:${backdropColor(layer)};width:${size.width}px;height:${size.height}px`,
  )
  const svg = document.createElementNS(SVG_NS, 'svg')
  svg.setAttribute('xmlns', SVG_NS)
  svg.setAttribute('width', String(size.width))
  svg.setAttribute('height', String(size.height))
  svg.setAttribute('viewBox', `0 0 ${size.width} ${size.height}`)
  const holder = document.createElementNS(SVG_NS, 'foreignObject')
  holder.setAttribute('width', '100%')
  holder.setAttribute('height', '100%')
  holder.appendChild(clone)
  svg.appendChild(holder)
  return new XMLSerializer().serializeToString(svg)
}

export function svgToPngBlob(
  svg: string,
  size: SnapshotSize,
  ratio: number = window.devicePixelRatio || 1,
): Promise<Blob> {
  return new Promise((resolve, reject) => {
    const img = new Image()
    img.onload = () => {
      const canvas = document.createElement('canvas')
      canvas.width = Math.round(size.width * ratio)
      canvas.height = Math.round(size.height * ratio)
      const ctx = canvas.getContext('2d')
      if (!ctx) {
        reject(new Error('no canvas context'))
        return
      }
      ctx.scale(ratio, ratio)
      ctx.drawImage(img, 0, 0, size.width, size.height)
      canvas.toBlob((blob) => {
        if (blob) resolve(blob)
        else reject(new Error('png encode failed'))
      }, 'image/png')
    }
    img.onerror = () => reject(new Error('svg render failed'))
    img.src = `data:image/svg+xml;charset=utf-8,${encodeURIComponent(svg)}`
  })
}

export function snapshotFileName(
  project: string,
  ext: 'svg' | 'png',
  now: Date = new Date(),
): string {
  const day = now.toISOString().slice(0, 10)
  return `${project}-map-${day}.${ext}`
}

// ref: 2b24f6962bb9

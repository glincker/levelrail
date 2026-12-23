// DEV only: outlines overflow, tall gaps and sparse cards through classes; never changes layout.
import { findGaps, isSparse } from './scan'

export const CLS_OVERFLOW = 'lr-dev-overflow'
export const CLS_GAP = 'lr-dev-gap'
export const CLS_SPARSE = 'lr-dev-sparse'
const STYLE_ID = 'lr-dev-debugger-style'
const SCAN_DELAY_MS = 400
const MAX_NODES = 4000

const CSS = `
.${CLS_OVERFLOW} { outline: 2px solid red !important; outline-offset: -2px; }
.${CLS_GAP} { outline: 2px dashed orange !important; outline-offset: 2px; }
.${CLS_SPARSE} { outline: 2px dotted dodgerblue !important; outline-offset: -2px; }
`

export interface ScanSummary {
  overflow: number
  gaps: number
  sparse: number
  screens: number
}

function box(el: Element): { top: number; bottom: number } {
  const r = el.getBoundingClientRect()
  return { top: r.top, bottom: r.bottom }
}

function clipsHorizontally(el: Element): boolean {
  const style = getComputedStyle(el)
  if (style.display === 'inline') return false
  return style.overflowX !== 'auto' && style.overflowX !== 'scroll'
}

export function clearMarks(root: ParentNode = document): void {
  for (const cls of [CLS_OVERFLOW, CLS_GAP, CLS_SPARSE]) {
    root.querySelectorAll(`.${cls}`).forEach((el) => el.classList.remove(cls))
  }
}

export function scanDocument(root: HTMLElement = document.body): ScanSummary {
  clearMarks(root)
  const summary: ScanSummary = { overflow: 0, gaps: 0, sparse: 0, screens: 1 }
  const nodes = Array.from(root.querySelectorAll('*')).slice(0, MAX_NODES)
  for (const el of nodes) {
    if (el.closest('[data-lr-dev]')) continue
    if (
      el.clientWidth > 0 &&
      el.scrollWidth > el.clientWidth + 1 &&
      clipsHorizontally(el)
    ) {
      el.classList.add(CLS_OVERFLOW)
      summary.overflow++
    }
    const kids = Array.from(el.children).filter(
      (c) => c.getBoundingClientRect().height > 0,
    )
    if (kids.length >= 2 && getComputedStyle(el).display !== 'flex') {
      for (const i of findGaps(kids.map(box))) {
        kids[i]?.classList.add(CLS_GAP)
        summary.gaps++
      }
    }
    if (
      kids.length > 0 &&
      isSparse(box(el), kids.map(box)) &&
      /card|rounded/.test(
        `${el.getAttribute('data-slot') ?? ''} ${el.className}`,
      )
    ) {
      el.classList.add(CLS_SPARSE)
      summary.sparse++
    }
  }
  summary.screens = document.documentElement.scrollHeight / window.innerHeight
  return summary
}

// Watches added nodes only, so its own class marks never retrigger a scan; returns a stop function that also removes every mark.
export function startDebugger(onScan: (s: ScanSummary) => void): () => void {
  if (!document.getElementById(STYLE_ID)) {
    const style = document.createElement('style')
    style.id = STYLE_ID
    style.textContent = CSS
    document.head.appendChild(style)
  }
  let timer: ReturnType<typeof setTimeout> | undefined
  const run = () => onScan(scanDocument())
  const observer = new MutationObserver(() => {
    clearTimeout(timer)
    timer = setTimeout(run, SCAN_DELAY_MS)
  })
  observer.observe(document.body, { childList: true, subtree: true })
  window.addEventListener('resize', run)
  run()
  return () => {
    observer.disconnect()
    window.removeEventListener('resize', run)
    clearTimeout(timer)
    clearMarks()
    document.getElementById(STYLE_ID)?.remove()
  }
}

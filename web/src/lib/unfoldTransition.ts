import { MAIN_CONTENT_ID } from '../components/shell/SkipLink'

export type UnfoldTarget = 'canvas' | 'classic'

const MAX_NAMED = Number(import.meta.env.VITE_UNFOLD_MAX_ITEMS) || 40
const MAX_WAIT_MS = Number(import.meta.env.VITE_UNFOLD_MAX_WAIT_MS) || 800
const POLL_MS = 16
const SETTLE_MS = 48

// Classic list rows carry an anchor id, canvas cards carry a node id.
const ITEMS =
  '[id^="node-app-"], [id^="node-database-"], [data-node-id^="app:"], [data-node-id^="database:"]'
const DESTINATION: Record<UnfoldTarget, string> = {
  canvas: '[data-node-id^="app:"], [data-node-id^="database:"]',
  classic: '[id^="node-app-"], [id^="node-database-"]',
}

let named: HTMLElement[] = []
let run = 0

function transitionName(el: HTMLElement): string {
  const raw = el.dataset.nodeId ?? el.id.replace(/^node-/, '')
  return `unfold-${raw.replace(/[^a-zA-Z0-9_-]/g, '-')}`
}

function inViewport(el: HTMLElement): boolean {
  const r = el.getBoundingClientRect()
  return (
    r.width > 0 &&
    r.height > 0 &&
    r.bottom > 0 &&
    r.right > 0 &&
    r.top < window.innerHeight &&
    r.left < window.innerWidth
  )
}

function clearNames() {
  for (const el of named) el.style.viewTransitionName = ''
  named = []
}

function nameVisible() {
  const seen = new Set<string>()
  for (const el of document.querySelectorAll<HTMLElement>(ITEMS)) {
    if (named.length >= MAX_NAMED) break
    const name = transitionName(el)
    if (seen.has(name) || !inViewport(el)) continue
    seen.add(name)
    el.style.viewTransitionName = name
    named.push(el)
  }
}

const sleep = (ms: number) => new Promise((done) => setTimeout(done, ms))

// Timers, not animation frames: frames do not run while the old view is held.
async function waitForDestination(target: UnfoldTarget, old: Set<Element>) {
  const deadline = Date.now() + MAX_WAIT_MS
  while (Date.now() < deadline) {
    await sleep(POLL_MS)
    const fresh = [...document.querySelectorAll(DESTINATION[target])].some(
      (el) => !old.has(el),
    )
    if (fresh) break
  }
  await sleep(SETTLE_MS)
}

// Lazy chunks load before the old view is frozen, so the new one has something to show.
function preload(target: UnfoldTarget) {
  if (target !== 'canvas') return Promise.resolve()
  return Promise.all([
    import('../components/canvas/CanvasPage'),
    import('../components/canvasShell/CanvasShell'),
  ])
}

// Morphs app and database cards between the classic lists and the canvas.
export function unfold(target: UnfoldTarget, apply: () => void) {
  if (typeof document.startViewTransition !== 'function') {
    apply()
    return
  }
  const reduced =
    window.matchMedia?.('(prefers-reduced-motion: reduce)').matches ?? false
  const start = () => {
    const id = ++run
    const root = document.documentElement
    clearNames()
    root.dataset.unfold = reduced ? 'fade' : target
    if (!reduced) nameVisible()
    const transition = document.startViewTransition(async () => {
      const old = new Set<Element>(document.querySelectorAll(ITEMS))
      const hadItems = old.size > 0
      clearNames()
      apply()
      if (hadItems) await waitForDestination(target, old)
      else await sleep(SETTLE_MS)
      if (!reduced) nameVisible()
    })
    // A skipped transition rejects ready; the DOM update still happens.
    transition.ready.catch(() => undefined)
    void transition.finished
      .catch(() => undefined)
      .then(() => {
        if (id !== run) return
        clearNames()
        delete root.dataset.unfold
        // The switch that was clicked may be gone, so keyboard users land in the page.
        if (document.activeElement === document.body) {
          document
            .getElementById(MAIN_CONTENT_ID)
            ?.focus({ preventScroll: true })
        }
      })
  }
  void preload(target).then(start, start)
}

// ref: d1d3947874df

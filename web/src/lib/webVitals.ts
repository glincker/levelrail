// LCP, INP and long tasks of the dashboard itself. Samples stay in this browser's
// storage and are never sent anywhere.

export const PERF_STORAGE_KEY = 'levelrail.perf'

export interface PerfSample {
  at: string
  path: string
  lcpMs: number | null
  inpMs: number | null
  longTasks: number
  longTaskMs: number
}

interface EventEntry extends PerformanceEntry {
  interactionId?: number
}

const sampleCap = Number(import.meta.env.VITE_PERF_SAMPLES ?? 20)
const eventThresholdMs = Number(import.meta.env.VITE_PERF_EVENT_MS ?? 40)

// INP ignores one worst interaction for every 50.
export function inpOf(durations: number[]): number | null {
  if (durations.length === 0) return null
  const sorted = [...durations].sort((a, b) => b - a)
  const skip = Math.min(Math.floor(durations.length / 50), sorted.length - 1)
  return sorted[skip] ?? null
}

export function readPerfSamples(): PerfSample[] {
  try {
    const parsed: unknown = JSON.parse(
      localStorage.getItem(PERF_STORAGE_KEY) ?? '[]',
    )
    return Array.isArray(parsed) ? (parsed as PerfSample[]) : []
  } catch {
    return []
  }
}

export function savePerfSample(sample: PerfSample, cap = sampleCap): void {
  try {
    const rest = readPerfSamples().filter((s) => s.at !== sample.at)
    localStorage.setItem(
      PERF_STORAGE_KEY,
      JSON.stringify([...rest, sample].slice(-cap)),
    )
  } catch {
    // Storage can be full or blocked; a lost sample is fine.
  }
}

function observe(
  type: string,
  onEntry: (entry: PerformanceEntry) => void,
  extra: Record<string, unknown> = {},
): void {
  if (!PerformanceObserver.supportedEntryTypes.includes(type)) return
  new PerformanceObserver((list) => {
    list.getEntries().forEach(onEntry)
  }).observe({ type, buffered: true, ...extra })
}

// One sample per page load, rewritten each time the tab is hidden.
export function startWebVitals(): void {
  if (typeof PerformanceObserver === 'undefined') return
  const at = new Date().toISOString()
  const path = window.location.pathname
  let lcpMs: number | null = null
  let longTasks = 0
  let longTaskMs = 0
  const interactions = new Map<number, number>()

  observe('largest-contentful-paint', (e) => {
    lcpMs = Math.round(e.startTime)
  })
  observe(
    'event',
    (e) => {
      const id = (e as EventEntry).interactionId
      if (!id) return
      interactions.set(id, Math.max(interactions.get(id) ?? 0, e.duration))
    },
    { durationThreshold: eventThresholdMs },
  )
  observe('longtask', (e) => {
    longTasks += 1
    longTaskMs += Math.round(e.duration)
  })

  document.addEventListener('visibilitychange', () => {
    if (document.visibilityState !== 'hidden') return
    savePerfSample({
      at,
      path,
      lcpMs,
      inpMs: inpOf([...interactions.values()]),
      longTasks,
      longTaskMs,
    })
  })
}

// ref: 0521c7ffba5c

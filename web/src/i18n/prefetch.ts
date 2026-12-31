export interface PrefetchDeps {
  namespaces: readonly string[]
  isLoaded: (ns: string) => boolean
  load: (batch: string[]) => Promise<unknown>
  schedule: (run: () => void) => void
  batchSize: number
}

// Loads unloaded namespaces a few at a time while the browser is idle, so
// first visits to a screen do not suspend on a catalogue fetch.
export function prefetchNamespaces(deps: PrefetchDeps): void {
  const pending = deps.namespaces.filter((ns) => !deps.isLoaded(ns))
  const step = () => {
    const batch = pending.splice(0, Math.max(1, deps.batchSize))
    if (batch.length === 0) return
    void deps
      .load(batch)
      .catch(() => undefined)
      .then(() => {
        deps.schedule(step)
      })
  }
  deps.schedule(step)
}

export function scheduleIdle(run: () => void): void {
  if (typeof window.requestIdleCallback === 'function') {
    window.requestIdleCallback(run)
    return
  }
  window.setTimeout(run, 200)
}

// Read through `ns:key` or `{ ns }` without useTranslation loading them
// (prefetchCross.test.ts keeps this list complete).
export const CROSS_NAMESPACES: readonly string[] = [
  'alertLib',
  'appRows',
  'appServices',
  'attention',
  'attentionList',
  'backups',
  'buildAdvice',
  'certStatus',
  'cleanup',
  'deploys',
  'dns',
  'dnsSetup',
  'domains',
  'envEditor',
  'extensions',
  'formChecks',
  'functions',
  'help',
  'https',
  'imageFile',
  'integrations',
  'logSearchAll',
  'nas',
  'networkProxy',
  'newApp',
  'nodeCapacity',
  'nodes',
  'overviewSuggestions',
  'palette',
  'paletteSettings',
  'quickDatabase',
  'riskyApprovals',
  'settings',
  'settingsSections',
  'statePlaceholders',
  'statusText',
  'uiShared',
]

function segments(path: string): string[] {
  return path
    .split('/')
    .filter(Boolean)
    .map((s) => s.replace(/-(\w)/g, (_, c: string) => c.toUpperCase()))
}

// Narrows the catalogue to the current section, the nav targets and the
// cross-referenced namespaces; every other screen loads its own on first visit.
export function prefetchTargets(
  namespaces: readonly string[],
  pathname: string,
  navPaths: readonly string[],
): string[] {
  const wanted = new Set(CROSS_NAMESPACES)
  for (const path of navPaths) {
    const [first, second] = segments(path)
    if (!first) {
      wanted.add('dashboard')
      continue
    }
    wanted.add(first)
    if (second) {
      wanted.add(second)
      wanted.add(first + second.charAt(0).toUpperCase() + second.slice(1))
    }
  }
  const section = segments(pathname)[0]
  const prefixes = section ? [section, section.replace(/s$/, '')] : []
  const inSection = (ns: string) =>
    prefixes.some(
      (p) =>
        ns === p || (ns.startsWith(p) && /^[A-Z]/.test(ns.slice(p.length))),
    )
  return namespaces.filter((ns) => wanted.has(ns) || inSection(ns))
}

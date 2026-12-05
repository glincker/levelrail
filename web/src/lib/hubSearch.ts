// Hub URL state: the open view and its filters, so a filtered hub can be shared.

export type HubView = 'queue' | 'recent' | 'runners'

export const HUB_VIEWS: readonly HubView[] = ['queue', 'recent', 'runners']

export interface HubSearch {
  view?: HubView
  app?: string
  /** Recent view filters. */
  kind?: string
  status?: string
  /** Queue view filters. */
  type?: string
  state?: string
  blocker?: string
  project?: string
}

const TEXT_KEYS = [
  'app',
  'kind',
  'status',
  'type',
  'state',
  'blocker',
  'project',
] as const

/** Keeps known, non-empty string params and drops everything else. */
export function parseHubSearch(raw: object): HubSearch {
  const values = new Map<string, unknown>(Object.entries(raw))
  const out: HubSearch = {}
  const view = HUB_VIEWS.find((v) => v === values.get('view'))
  if (view && view !== 'queue') out.view = view
  for (const k of TEXT_KEYS) {
    const v = values.get(k)
    if (typeof v === 'string' && v !== '') out[k] = v
  }
  return out
}

// ref: 92a5c215fbef

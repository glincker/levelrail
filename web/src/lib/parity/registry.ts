export type ParityKind = 'project' | 'app' | 'database' | 'service'

export type InspectorTabId = string

export type CanvasEntry =
  | { kind: 'inspector-tab'; tab: InspectorTabId }
  | { kind: 'node-action'; id: string }
  | { kind: 'deep-link'; reason: string }

export interface ParityAction {
  id: string
  kind: ParityKind
  /** Dashboard route pattern, as written in the route tree. */
  dashboard: string
  canvas: CanvasEntry
}

const NOT_EMBEDDED = 'tab body lives in the route file, not yet embeddable'

function appTab(slug: string, reason = NOT_EMBEDDED): ParityAction {
  return {
    id: `app.${slug}`,
    kind: 'app',
    dashboard: `/apps/$name/${slug}`,
    canvas: { kind: 'deep-link', reason },
  }
}

function inspectorTab(slug: string): ParityAction {
  return {
    id: `app.${slug}`,
    kind: 'app',
    dashboard: `/apps/$name/${slug}`,
    canvas: { kind: 'inspector-tab', tab: slug },
  }
}

function dbRoute(slug: string, reason = NOT_EMBEDDED): ParityAction {
  return {
    id: `db.${slug}`,
    kind: 'database',
    dashboard:
      slug === 'index' ? '/databases/$name' : `/databases/$name/${slug}`,
    canvas: { kind: 'deep-link', reason },
  }
}

const LINK_ONLY = 'node panel offers a link, no inline view yet'

// Only entries that exist on the canvas today are node-action; the rest are
// honest deep-links so the count can only go down as tabs move over.
export const PARITY_ACTIONS: readonly ParityAction[] = [
  {
    id: 'project.topology',
    kind: 'project',
    dashboard: '/projects/$id/topology',
    canvas: {
      kind: 'deep-link',
      reason: 'older graph page, canvas replaces it',
    },
  },
  {
    id: 'project.environments',
    kind: 'project',
    dashboard: '/projects/$id/environments/$envId',
    canvas: {
      kind: 'deep-link',
      reason: 'environment pages have no canvas view',
    },
  },
  {
    id: 'project.environments-compare',
    kind: 'project',
    dashboard: '/projects/$id/environments/compare',
    canvas: {
      kind: 'deep-link',
      reason: 'environment pages have no canvas view',
    },
  },
  {
    id: 'project.backups',
    kind: 'project',
    dashboard: '/backups',
    canvas: { kind: 'deep-link', reason: 'backup list spans projects' },
  },
  {
    id: 'project.schedules',
    kind: 'project',
    dashboard: '/schedules',
    canvas: { kind: 'deep-link', reason: 'schedule list spans projects' },
  },
  {
    id: 'project.alerts',
    kind: 'project',
    dashboard: '/alerts',
    canvas: { kind: 'deep-link', reason: 'alert list spans projects' },
  },
  {
    id: 'service.scale',
    kind: 'service',
    dashboard: '/apps/$name/overview',
    canvas: { kind: 'node-action', id: 'scale-replicas' },
  },
  {
    id: 'service.restart',
    kind: 'service',
    dashboard: '/apps/$name/overview',
    canvas: { kind: 'node-action', id: 'restart' },
  },
  inspectorTab('overview'),
  inspectorTab('deploys'),
  appTab('source'),
  appTab('delivery'),
  appTab('previews'),
  inspectorTab('deploy-settings'),
  appTab('pipelines'),
  appTab('go-live'),
  inspectorTab('domains'),
  appTab('loadbalancer'),
  appTab('load-balancer'),
  appTab('network'),
  appTab('cache'),
  appTab('forms'),
  appTab('static-routes'),
  inspectorTab('environment'),
  appTab('services'),
  appTab('resources'),
  appTab('sleep'),
  appTab('volumes'),
  appTab('health'),
  appTab('containers'),
  appTab('scheduled-tasks'),
  appTab('feature-flags'),
  appTab('split-testing'),
  appTab('integrations'),
  inspectorTab('metrics'),
  inspectorTab('logs'),
  appTab('log-pipeline'),
  appTab('requests'),
  appTab('traffic'),
  appTab('traces'),
  appTab('streams'),
  appTab('errors'),
  appTab('alerts'),
  appTab('exec'),
  dbRoute('index', LINK_ONLY),
  dbRoute('overview', LINK_ONLY),
  dbRoute('access'),
  dbRoute('branches'),
  dbRoute('console'),
  dbRoute('credentials'),
  dbRoute('explorer'),
  dbRoute('extensions'),
  dbRoute('integrations'),
  dbRoute('logs', LINK_ONLY),
  dbRoute('metrics', LINK_ONLY),
  dbRoute('network'),
  dbRoute('networking'),
  dbRoute('resources'),
  dbRoute('settings'),
  dbRoute('slow-queries'),
  dbRoute('upgrades'),
]

export function parityById(id: string): ParityAction | undefined {
  return PARITY_ACTIONS.find((a) => a.id === id)
}

export function parityByRoute(route: string): ParityAction[] {
  return PARITY_ACTIONS.filter((a) => a.dashboard === route)
}

export function deepLinkActions(): ParityAction[] {
  return PARITY_ACTIONS.filter((a) => a.canvas.kind === 'deep-link')
}

// ref: 2d3113330d11

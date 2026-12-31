// Per-page palette actions as pure data, so the registry is testable without React.
// `cli` is the real CLI verb shown as secondary text; `chordTo` resolves a go chord when one exists.

export type PageActionKind =
  | 'restart'
  | 'redeploy'
  | 'stop'
  | 'start'
  | 'backup'
  | 'navigate'
  | 'cordon'
  | 'uncordon'

export interface PageActionSpec {
  id: string
  kind: PageActionKind
  /** Locale key under palette:pageActions. */
  labelKey: string
  /** CLI command template; {name} is replaced with the resource id. */
  cli: string
  /** Destructive or state changing: goes through the palette confirm step. */
  confirm?: boolean
  /** Route whose go chord is shown as the shortcut hint, when it has one. */
  chordTo?: string
  /** Navigation target for kind 'navigate'. */
  to?: string
  search?: Record<string, string>
  hash?: string
}

export interface PageActionContext {
  resource: string
  /** Node schedulable flag, when known; picks cordon or uncordon. */
  schedulable?: boolean
  /** App or database suspended flag; unknown offers neither stop nor start. */
  suspended?: boolean
  /** Static sites have no container to stop or start. */
  isStatic?: boolean
  /** Owning app of the domain on the page, needed to verify it. */
  domainApp?: string
  /** Database has a backup target and can be backed up right now. */
  backupReady?: boolean
}

export type PageResource = 'app' | 'database' | 'node' | 'domain'

const PAGE_PATTERNS: ReadonlyArray<[PageResource, RegExp]> = [
  ['app', /^\/apps\/([^/]+)/],
  ['database', /^\/databases\/([^/]+)/],
  ['node', /^\/nodes\/([^/]+)/],
  ['domain', /^\/domains\/([^/]+)/],
]
const NON_RESOURCE = new Set(['new', 'certificates', 'bootstrap-scripts'])

/** Resource kind and id for a pathname, or null on list and other pages. */
export function pageResource(
  pathname: string,
): { kind: PageResource; id: string } | null {
  for (const [kind, re] of PAGE_PATTERNS) {
    const raw = re.exec(pathname)?.[1]
    if (!raw) continue
    let id = raw
    try {
      id = decodeURIComponent(raw)
    } catch {
      // keep the raw segment
    }
    if (NON_RESOURCE.has(id)) return null
    return { kind, id }
  }
  return null
}

// The database page opens its own confirm for ?action=, so none is set here.
function databasePowerActions(ctx: PageActionContext): PageActionSpec[] {
  if (ctx.suspended === undefined) return []
  const verbs = ctx.suspended
    ? (['start'] as const)
    : (['restart', 'stop'] as const)
  return verbs.map((verb) => ({
    id: verb,
    kind: 'navigate',
    labelKey: verb,
    cli: `lrail databases ${verb} {name}`,
    to: '/databases/$name/overview',
    search: { action: verb },
  }))
}

function powerActions(ctx: PageActionContext): PageActionSpec[] {
  if (ctx.isStatic || ctx.suspended === undefined) return []
  const verb = ctx.suspended ? 'start' : 'stop'
  return [
    {
      id: verb,
      kind: verb,
      labelKey: verb,
      cli: `lrail apps ${verb} {name}`,
      confirm: verb === 'stop',
    },
  ]
}

export function pageActionSpecs(
  kind: PageResource,
  ctx: PageActionContext,
): PageActionSpec[] {
  switch (kind) {
    case 'app':
      return [
        ...powerActions(ctx),
        {
          id: 'restart',
          kind: 'restart',
          labelKey: 'restart',
          cli: 'lrail apps restart {name}',
          confirm: true,
        },
        {
          id: 'redeploy',
          kind: 'redeploy',
          labelKey: 'redeploy',
          cli: 'lrail apps deploy {name}',
          confirm: true,
        },
        {
          // The deploys tab opens its own confirm with the impact view.
          id: 'rollback',
          kind: 'navigate',
          labelKey: 'rollback',
          cli: 'lrail apps rollback {name}',
          to: '/apps/$name/deploys',
          search: { action: 'rollback' },
        },
        {
          id: 'add-domain',
          kind: 'navigate',
          labelKey: 'addDomain',
          cli: 'lrail domains add {name} <domain>',
          to: '/apps/$name/domains',
        },
      ]
    case 'database':
      return [
        ...databasePowerActions(ctx),
        {
          id: 'backup',
          kind: ctx.backupReady ? 'backup' : 'navigate',
          labelKey: 'backupNow',
          cli: 'lrail databases bulk backup {name}',
          to: '/databases/$name/overview',
          hash: 'backups',
        },
        {
          id: 'console',
          kind: 'navigate',
          labelKey: 'openConsole',
          cli: 'lrail databases query {name} --sql "..."',
          to: '/databases/$name/console',
        },
      ]
    case 'node':
      return [
        ctx.schedulable === false
          ? {
              id: 'uncordon',
              kind: 'uncordon',
              labelKey: 'uncordon',
              cli: 'lrail nodes uncordon {name}',
              confirm: true,
            }
          : {
              id: 'cordon',
              kind: 'cordon',
              labelKey: 'cordon',
              cli: 'lrail nodes cordon {name}',
              confirm: true,
            },
      ]
    case 'domain':
      return [
        {
          id: 'check-tls',
          kind: 'navigate',
          labelKey: 'checkTls',
          cli: 'lrail domains tls-check {name}',
          to: '/domains/$domain',
          search: { tab: 'overview' },
        },
        {
          id: 'reissue',
          kind: 'navigate',
          labelKey: 'reissueCert',
          cli: 'lrail domains cert {name}',
          to: '/domains/$domain',
          search: { fix: 'renew' },
        },
      ]
  }
}

// ref: 0b2350517401

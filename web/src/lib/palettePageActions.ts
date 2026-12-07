// Per-page palette actions as pure data, so the registry is testable without React.
// `cli` is the real CLI verb shown as secondary text; `chordTo` resolves a go chord when one exists.

export type PageActionKind =
  'restart' | 'redeploy' | 'navigate' | 'cordon' | 'uncordon'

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
  /** Owning app of the domain on the page, needed to verify it. */
  domainApp?: string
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

export function pageActionSpecs(
  kind: PageResource,
  ctx: PageActionContext,
): PageActionSpec[] {
  switch (kind) {
    case 'app':
      return [
        {
          id: 'restart',
          kind: 'restart',
          labelKey: 'restart',
          cli: 'levelrail apps restart {name}',
          confirm: true,
        },
        {
          id: 'redeploy',
          kind: 'redeploy',
          labelKey: 'redeploy',
          cli: 'levelrail apps deploy {name}',
          confirm: true,
        },
        {
          id: 'add-domain',
          kind: 'navigate',
          labelKey: 'addDomain',
          cli: 'levelrail domains add {name} <domain>',
          to: '/apps/$name/domains',
        },
      ]
    case 'database':
      return [
        {
          id: 'backup',
          kind: 'navigate',
          labelKey: 'backupNow',
          cli: 'levelrail databases bulk backup {name}',
          to: '/databases/$name/overview',
          hash: 'backups',
        },
        {
          id: 'console',
          kind: 'navigate',
          labelKey: 'openConsole',
          cli: 'levelrail databases query {name} --sql "..."',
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
              cli: 'levelrail nodes uncordon {name}',
              confirm: true,
            }
          : {
              id: 'cordon',
              kind: 'cordon',
              labelKey: 'cordon',
              cli: 'levelrail nodes cordon {name}',
              confirm: true,
            },
      ]
    case 'domain':
      return [
        {
          id: 'check-tls',
          kind: 'navigate',
          labelKey: 'checkTls',
          cli: 'levelrail domains tls-check {name}',
          to: '/domains/$domain',
          search: { tab: 'overview' },
        },
        {
          id: 'reissue',
          kind: 'navigate',
          labelKey: 'reissueCert',
          cli: 'levelrail domains cert {name}',
          to: '/domains/$domain',
          search: { fix: 'renew' },
        },
      ]
  }
}

// ref: 0b2350517401

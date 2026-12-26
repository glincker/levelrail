import { scoreResolve } from './paletteSearch'

// Resolves a typed name, domain or id to a resource page from lists the app already holds.

export type ResourceKind =
  | 'app'
  | 'domain'
  | 'node'
  | 'database'
  | 'deployment'
  | 'certificate'
  | 'stack'
  | 'model'
  | 'zone'

export interface ResourceRef {
  kind: ResourceKind
  label: string
  /** Owning app or similar, matched below the label. */
  context?: string
  to: string
  params?: Record<string, string>
  search?: Record<string, string>
}

export interface CatalogInput {
  apps?: ReadonlyArray<{ name: string }>
  nodes?: ReadonlyArray<{ id: string; name: string }>
  databases?: ReadonlyArray<{ name: string }>
  domains?: ReadonlyArray<{ domain: string; service_name: string }>
  certificates?: ReadonlyArray<{ domain: string; apps?: string[] }>
  deployments?: ReadonlyArray<{ id: string; app: string }>
  stacks?: ReadonlyArray<{ name: string }>
  models?: ReadonlyArray<{ name: string }>
  zones?: ReadonlyArray<{ name: string }>
}

const MAX_DEPLOYS = 200

export function buildCatalog(input: CatalogInput): ResourceRef[] {
  const out: ResourceRef[] = []
  for (const a of input.apps ?? []) {
    out.push({
      kind: 'app',
      label: a.name,
      to: '/apps/$name',
      params: { name: a.name },
    })
  }
  for (const n of input.nodes ?? []) {
    out.push({
      kind: 'node',
      label: n.name,
      context: n.id,
      to: '/nodes/$id',
      params: { id: n.id },
    })
  }
  for (const d of input.databases ?? []) {
    out.push({
      kind: 'database',
      label: d.name,
      to: '/databases/$name',
      params: { name: d.name },
    })
  }
  for (const d of input.domains ?? []) {
    out.push({
      kind: 'domain',
      label: d.domain,
      context: d.service_name,
      to: '/domains/$domain',
      params: { domain: d.domain },
      search: { app: '' },
    })
  }
  for (const c of input.certificates ?? []) {
    out.push({
      kind: 'certificate',
      label: c.domain,
      context: c.apps?.join(' '),
      to: '/domains/certificates',
    })
  }
  for (const d of (input.deployments ?? []).slice(0, MAX_DEPLOYS)) {
    out.push({
      kind: 'deployment',
      label: d.id,
      context: d.app,
      to: '/deploy-events/$id',
      params: { id: d.id },
    })
  }
  for (const s of input.stacks ?? []) {
    out.push({
      kind: 'stack',
      label: s.name,
      to: '/settings/stacks',
      search: { stack: s.name },
    })
  }
  for (const m of input.models ?? []) {
    out.push({
      kind: 'model',
      label: m.name,
      to: '/models/$name',
      params: { name: m.name },
    })
  }
  for (const z of input.zones ?? []) {
    out.push({
      kind: 'zone',
      label: z.name,
      to: '/dns/$zone',
      params: { zone: z.name },
    })
  }
  return out
}

/** Best matches first. A match on the label beats one on the context; loose subsequence matches are dropped. */
export function resolveResources(
  query: string,
  catalog: readonly ResourceRef[],
  limit: number,
): ResourceRef[] {
  const q = query.trim().toLowerCase()
  if (q === '' || /\s/.test(q)) return []
  const scored: Array<{ ref: ResourceRef; score: number }> = []
  for (const ref of catalog) {
    const label = scoreResolve(q, ref.label)
    const ctx = ref.context ? scoreResolve(q, ref.context) : null
    const score = Math.max(label ?? -1, ctx === null ? -1 : ctx - 1)
    if (score >= 0) scored.push({ ref, score })
  }
  scored.sort((a, b) => b.score - a.score)
  return scored.slice(0, limit).map((s) => s.ref)
}

// ref: 34e1a4e26baa

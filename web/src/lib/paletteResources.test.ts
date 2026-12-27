import { describe, expect, it } from 'vitest'
import { buildCatalog, resolveResources } from './paletteResources'
import { pageActionSpecs, pageResource } from './palettePageActions'

describe('page actions by route', () => {
  it('lists node actions and picks cordon or uncordon', () => {
    const page = pageResource('/nodes/n-1')
    expect(page).toEqual({ kind: 'node', id: 'n-1' })
    const ids = (schedulable: boolean) =>
      pageActionSpecs('node', { resource: 'n-1', schedulable }).map((s) => s.id)
    expect(ids(true)).toEqual(['cordon'])
    expect(ids(false)).toEqual(['uncordon'])
  })

  it('lists app, database and domain actions, destructive ones confirm', () => {
    const app = pageActionSpecs('app', { resource: 'web' })
    expect(app.filter((s) => s.confirm).map((s) => s.id)).toEqual([
      'restart',
      'redeploy',
    ])
    expect(app.find((s) => s.id === 'rollback')?.search).toEqual({
      action: 'rollback',
    })
    expect(
      pageActionSpecs('database', { resource: 'db' }).map((s) => s.id),
    ).toEqual(['backup', 'console'])
    expect(
      pageActionSpecs('domain', { resource: 'a.dev' }).map((s) => s.id),
    ).toEqual(['check-tls', 'reissue'])
  })

  it('offers exactly one of stop or start, and neither for static sites', () => {
    const power = (suspended?: boolean, isStatic?: boolean) =>
      pageActionSpecs('app', { resource: 'web', suspended, isStatic })
        .map((s) => s.id)
        .filter((id) => id === 'stop' || id === 'start')
    expect(power(false)).toEqual(['stop'])
    expect(power(true)).toEqual(['start'])
    expect(power(false, true)).toEqual([])
    expect(power()).toEqual([])
  })

  it('has no page actions on list and create pages', () => {
    expect(pageResource('/nodes')).toBeNull()
    expect(pageResource('/databases/new')).toBeNull()
    expect(pageResource('/domains/certificates')).toBeNull()
  })
})

describe('resolveResources', () => {
  const catalog = buildCatalog({
    apps: [{ name: 'storefront' }],
    domains: [{ domain: 'shop.example.com', service_name: 'storefront' }],
    nodes: [{ id: 'abc123', name: 'edge-1' }],
    deployments: [{ id: 'dep-9f31', app: 'storefront' }],
  })

  it('resolves a domain typed with one typo to its page', () => {
    const [hit] = resolveResources('shpo.example.com', catalog, 3)
    expect(hit?.to).toBe('/domains/$domain')
    expect(hit?.params).toEqual({ domain: 'shop.example.com' })
  })

  it('opens stacks, models and DNS zones on their own pages', () => {
    const extra = buildCatalog({
      stacks: [{ name: 'billing' }],
      models: [{ name: 'llama' }],
      zones: [{ name: 'acme.dev' }],
    })
    expect(resolveResources('billing', extra, 1)[0]?.search).toEqual({
      stack: 'billing',
    })
    expect(resolveResources('llama', extra, 1)[0]?.to).toBe('/models/$name')
    expect(resolveResources('acme', extra, 1)[0]?.params).toEqual({
      zone: 'acme.dev',
    })
  })

  it('resolves a deploy id prefix and ignores loose subsequences', () => {
    expect(resolveResources('dep-9f', catalog, 3)[0]?.kind).toBe('deployment')
    expect(resolveResources('sfnt', catalog, 3)).toEqual([])
  })
})

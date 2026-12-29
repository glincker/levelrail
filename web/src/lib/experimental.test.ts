import { describe, expect, it } from 'vitest'
import {
  allGlobalItems,
  visibleAppSections,
} from '../components/shell/navModel'
import { visibleSettingsSections } from './settingsNav'
import { isRedirect } from '@tanstack/react-router'
import { QueryClient } from '@tanstack/react-query'
import { devModeQueryOptions } from '../queries/devMode'
import {
  isFeatureLocked,
  isFeatureVisible,
  lockedSearch,
  requireExperimental,
  safeReturnPath,
} from './experimental'

const gatedGlobal = [
  ['/loadbalancers', 'load-balancer'],
  ['/models', 'ai-models'],
] as const

describe('isFeatureVisible', () => {
  it.each([
    [undefined, [], true],
    ['iac', [], false],
    ['iac', ['iac'], true],
    ['iac', ['ai-chat'], false],
  ] as const)('%s with %j is %s', (feature, enabled, want) => {
    expect(isFeatureVisible(feature, enabled)).toBe(want)
  })
})

describe('experimental navigation', () => {
  // Gated pages now live in folded tab strips, so search every global page.
  const allItems = () => allGlobalItems()

  it.each(gatedGlobal)('keeps %s listed and locked until %s is on', (to, f) => {
    const item = allItems().find((i) => i.to === to)
    expect(item?.feature).toBe(f)
    expect(isFeatureLocked(item?.feature, [])).toBe(true)
    expect(isFeatureLocked(item?.feature, [f])).toBe(false)
  })

  it('lists the per-app load balancer entry for the renderer to lock', () => {
    const lb = visibleAppSections()
      .flatMap((s) => s.items)
      .find((i) => i.slug === 'loadbalancer')
    expect(lb?.feature).toBe('load-balancer')
  })

  it('lists gated settings pages with their feature', () => {
    const items = visibleSettingsSections().flatMap((s) => s.items)
    const cases: [string, string][] = [
      ['/settings/ai-assistant', 'ai-chat'],
      ['/settings/infrastructure', 'iac'],
    ]
    for (const [to, f] of cases) {
      expect(items.find((i) => i.to === to)?.feature).toBe(f)
    }
  })
})

describe('locked destination targets', () => {
  it.each([
    [
      'load-balancer',
      '/loadbalancers',
      { feature: 'load-balancer', from: '/loadbalancers' },
    ],
    ['iac', undefined, { feature: 'iac' }],
    ['iac', '//evil.example', { feature: 'iac' }],
    ['iac', 'https://evil.example', { feature: 'iac' }],
    [
      'ai-chat',
      '/apps/web?tab=1',
      { feature: 'ai-chat', from: '/apps/web?tab=1' },
    ],
  ] as const)('%s from %s', (feature, from, want) => {
    expect(lockedSearch(feature, from)).toEqual(want)
  })
})

describe('requireExperimental', () => {
  const clientWith = (experimental: string[]) => {
    const client = new QueryClient()
    client.setQueryData(devModeQueryOptions().queryKey, {
      enabled: false,
      experimental,
    })
    return client
  }

  it('passes when the feature is on', async () => {
    await expect(
      requireExperimental(
        clientWith(['iac']),
        'iac',
        '/settings/infrastructure',
      ),
    ).resolves.toBeUndefined()
  })

  it('redirects to Beta features carrying the feature and return path', async () => {
    const err: unknown = await requireExperimental(
      clientWith([]),
      'load-balancer',
      '/loadbalancers',
    ).catch((e: unknown) => e)
    expect(isRedirect(err)).toBe(true)
    expect(err).toMatchObject({
      options: {
        to: '/settings/beta-features',
        search: { feature: 'load-balancer', from: '/loadbalancers' },
      },
    })
  })
})

describe('safeReturnPath control characters', () => {
  it('rejects control characters and backslashes', () => {
    expect(safeReturnPath('/\t/evil.example')).toBeUndefined()
    expect(safeReturnPath('/\n/evil.example')).toBeUndefined()
    expect(safeReturnPath('/\\evil.example')).toBeUndefined()
  })
})

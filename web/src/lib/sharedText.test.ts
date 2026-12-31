import { readFileSync } from 'node:fs'
import { join } from 'node:path'
import { beforeAll, describe, expect, it } from 'vitest'
import { computeSuggestions } from '../components/overview/suggestions'
import { setTranslator, translateShared } from './activeLocale'
import { buildAttentionItems } from './attention'
import { matchHintForText } from './buildLogHints'
import { certRenewalBadge, certStatusMeta } from './certStatus'
import { computeDeployStages } from './deployStages'
import { BASE_DOCS, GO_TARGETS } from './shortcuts'
import { statusText } from './statusText'

describe('English defaults', () => {
  it('picks the singular default and fills values without i18n', () => {
    const values = { count: 1, defaultValue_one: '{{count}} day' }
    expect(translateShared('x:y', '{{count}} days', values)).toBe('1 day')
  })
})

describe('data module text', () => {
  const used = new Map<string, string>()

  beforeAll(() => {
    setTranslator((key) => {
      used.set(key, key)
      return `~${key}`
    })
  })

  it('goes through the translator and keeps ids', () => {
    expect(GO_TARGETS.j?.label).toBe('~palette:goTargets.j')
    expect(BASE_DOCS[0]?.description).toBe('~palette:baseDocs.palette')
    expect(statusText('Healthy')).toBe('~statusText:healthy')
    expect(statusText('Custom')).toBe('Custom')
    expect(certStatusMeta.expired.label).toBe('~certStatus:expired')
    expect(certRenewalBadge({ renewal: 'stalled' })?.label).toBe(
      '~certStatus:renewalStalled',
    )
    expect(matchHintForText('no space left on device')).toMatchObject({
      id: 'disk-space',
      title: '~buildAdvice:hints.disk-space.title',
    })
    const [build] = computeDeployStages(
      {
        id: 'd',
        service_name: 'web',
        image: 'web:1',
        source: 'image',
        status: 'queued',
        started_at: '2026-01-01T00:00:00Z',
      },
      [],
      true,
    )
    expect(build).toMatchObject({
      key: 'build',
      label: '~buildAdvice:stage.build',
    })
    const [node] = buildAttentionItems({
      disk: {
        level: 'critical',
        freePercent: 1,
        freeBytes: 1,
        reclaimableBytes: 1,
      },
    })
    expect(node).toMatchObject({
      id: 'disk',
      title: '~attentionList:diskFull',
    })
    const [suggestion] = computeSuggestions({
      app: {
        health: {},
        resources: {},
        domains: [],
        env_dirty: true,
        suspended: true,
      },
      gitSourceKnown: false,
      hasGitSource: false,
      dismissed: new Set(),
    })
    expect(suggestion?.action).toMatchObject({
      kind: 'restart',
      label: '~overviewSuggestions:restartToApply',
    })
  })

  it('has every requested key in the en locale', () => {
    for (const full of used.keys()) {
      const [ns, path = ''] = full.split(':')
      let node: unknown = JSON.parse(
        readFileSync(join(__dirname, `../locales/en/${ns}.json`), 'utf8'),
      )
      for (const part of path.split('.')) {
        node = (node as Record<string, unknown> | undefined)?.[part]
      }
      expect(node, full).toBeTypeOf('string')
    }
  })
})

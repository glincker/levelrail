import { describe, expect, it } from 'vitest'
import { missingSources, pickSuggestion } from '@/queries/connectedSources'
import type { DashboardTemplate } from '@/types/dashboards'

const doc = { version: 1 as const, name: 'K8s', widgets: [] }
const k8s: DashboardTemplate = { key: 'k8s', requires: ['kubernetes'], doc }
const plain: DashboardTemplate = { key: 'fleet', doc }

describe('pack suggestions', () => {
  it('lists sources that are not connected', () => {
    expect(missingSources(['kubernetes', 'aws'], new Set(['aws']))).toEqual([
      'kubernetes',
    ])
    expect(missingSources(undefined, new Set())).toEqual([])
  })

  it('suggests a source-bound pack only once connected and not dismissed', () => {
    const none = () => false
    expect(pickSuggestion([plain, k8s], new Set(), none)).toBeUndefined()
    expect(pickSuggestion([plain, k8s], new Set(['kubernetes']), none)).toBe(
      k8s,
    )
    expect(
      pickSuggestion([k8s], new Set(['kubernetes']), (k) => k === 'pack:k8s'),
    ).toBeUndefined()
  })
})

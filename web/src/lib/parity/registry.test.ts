import { readdirSync } from 'node:fs'
import path from 'node:path'
import { describe, expect, it } from 'vitest'
import { APP_TAB_GROUPS } from '../appTabGroups'
import { APP_NAV_SECTIONS } from '../../components/shell/navModel'
import {
  PARITY_ACTIONS,
  deepLinkActions,
  parityById,
  parityByRoute,
} from './registry'

const DB_DIR = path.resolve(import.meta.dirname, '../../routes/databases/$name')

// Lowering this is the goal: each tab that moves into the inspector drops it.
const EXPECTED_DEEP_LINKS = 59

describe('parity registry', () => {
  it('has unique ids', () => {
    const ids = PARITY_ACTIONS.map((a) => a.id)
    expect(new Set(ids).size).toBe(ids.length)
  })

  it('gives every action a canvas entry, deep links with a reason', () => {
    for (const a of PARITY_ACTIONS) {
      expect(['inspector-tab', 'node-action', 'deep-link']).toContain(
        a.canvas.kind,
      )
      if (a.canvas.kind === 'deep-link') {
        expect(a.canvas.reason.trim(), a.id).not.toBe('')
      }
    }
  })

  it('has a row for every app tab in the nav and the tab groups', () => {
    const slugs = new Set([
      ...APP_NAV_SECTIONS.flatMap((s) => s.items.map((i) => i.slug)),
      ...APP_TAB_GROUPS.flatMap((g) => g.slugs),
    ])
    const missing = [...slugs].filter((s) => !parityById(`app.${s}`))
    expect(missing).toEqual([])
  })

  it('has a row for every database route', () => {
    const slugs = readdirSync(DB_DIR)
      .filter((f) => f.endsWith('.tsx'))
      .map((f) => f.replace(/\.tsx$/, ''))
    const missing = slugs.filter((s) => !parityById(`db.${s}`))
    expect(missing).toEqual([])
  })

  it('looks rows up by dashboard route', () => {
    expect(parityByRoute('/apps/$name/logs').map((a) => a.id)).toEqual([
      'app.logs',
    ])
  })

  it('pins the deep-link count so it can only go down', () => {
    expect(deepLinkActions()).toHaveLength(EXPECTED_DEEP_LINKS)
  })
})

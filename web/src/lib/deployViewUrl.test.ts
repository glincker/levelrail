import { beforeEach, describe, expect, it } from 'vitest'
import { EMPTY_DEPLOY_FILTERS } from './deployAttemptFilter'
import {
  deployPageURL,
  readHistoryView,
  readLogView,
  writeHistoryView,
  writeLogView,
} from './deployViewUrl'

describe('deployViewUrl', () => {
  beforeEach(() => {
    window.history.replaceState(null, '', '/apps/web/deploys?other=1#L4')
  })

  it('round trips history filters and keeps unrelated parts of the URL', () => {
    const filters = { ...EMPTY_DEPLOY_FILTERS, query: 'fix', branch: 'main' }
    writeHistoryView(filters, 'failed')
    expect(readHistoryView()).toEqual({ filters, kind: 'failed' })
    expect(window.location.search).toContain('other=1')
    expect(window.location.hash).toBe('#L4')
  })

  it('drops parameters at their defaults', () => {
    writeHistoryView({ ...EMPTY_DEPLOY_FILTERS, query: 'x' }, 'failed')
    writeHistoryView(EMPTY_DEPLOY_FILTERS, 'all')
    expect(window.location.search).toBe('?other=1')
  })

  it('round trips the log search and ignores an unknown level', () => {
    writeLogView({ text: 'npm -debug', stderrOnly: false, level: 'errors' })
    expect(readLogView()).toMatchObject({
      text: 'npm -debug',
      level: 'errors',
    })
    window.history.replaceState(null, '', '/x?loglevel=loud')
    expect(readLogView().level).toBe('all')
  })

  it('builds an absolute link to a deploy', () => {
    expect(deployPageURL('web', 'dep_1')).toBe(
      `${window.location.origin}/apps/web/deploys/dep_1/logs`,
    )
  })
})

import { describe, expect, it } from 'vitest'
import type { AttentionItem } from './attention'
import type { SuggestionSpec } from './fleetSuggestions'
import { buildProblems } from './dashboardProblems'
import i18next from 'i18next'
import { attentionToSuggestions } from './fleetSuggestions'
import { errorCause } from './plainError'

const RAW =
  'create "web-b72": docker: Error response from daemon: Conflict. The container name "/web-b72" is already in use by container "6362".'

function specsFor(items: AttentionItem[]): SuggestionSpec[] {
  return items.map((i) => ({
    id: i.id,
    tone: 'danger',
    title: i.title,
    detail: i.detail,
    actions: [{ label: 'Fix', spec: { kind: 'system' }, primary: true }],
  }))
}

const build = (items: AttentionItem[]) => buildProblems(items, specsFor(items))

describe('buildProblems', () => {
  it('folds a failing app and its failed deploy into one plain row', () => {
    const problems = build([
      {
        id: 'app:web',
        severity: 'critical',
        title: `web: CreateFailed: ${RAW}`,
        detail: RAW,
        target: { kind: 'app', name: 'web' },
      },
      {
        id: 'deploy:web',
        severity: 'critical',
        title: 'Deploy of web failed',
        detail: RAW,
        target: { kind: 'deploy', app: 'web', image: 'nginx' },
      },
    ])
    expect(problems).toHaveLength(1)
    expect(problems[0]).toMatchObject({
      ids: ['app:web', 'deploy:web'],
      headline: { key: 'appStart', name: 'web' },
      why: 'nameTaken',
      action: { key: 'recreate', spec: { kind: 'restart', app: 'web' } },
    })
  })

  it('reads doctor codes and never titles a row with raw error text', () => {
    const [port, unknown] = build([
      {
        id: 'doctor:Port 443 available',
        legacyIds: ['doctor:port_443'],
        severity: 'critical',
        title: 'Failed check: Port 443 available',
        detail: 'in use by another process',
        target: { kind: 'system' },
      },
      {
        id: 'x',
        severity: 'warning',
        title: `boom: ${RAW}`,
        detail: 'zzz',
        target: { kind: 'path', to: '/x' },
      },
    ])
    expect(port?.headline).toMatchObject({ key: 'portTaken', port: '443' })
    expect(unknown?.headline.key).toBe('generic')
  })

  it('folds apps stopped by a full disk into one cleanup row', () => {
    const problems = build(
      ['web', 'api'].map((name) => ({
        id: `app:${name}`,
        severity: 'critical',
        title: `${name}: CreateFailed`,
        detail: 'write /data: no space left on device',
        target: { kind: 'app', name },
      })),
    )
    expect(problems).toHaveLength(1)
    expect(problems[0]).toMatchObject({
      ids: ['app:web', 'app:api'],
      headline: { key: 'appsDiskFull', count: 2 },
      action: { key: 'cleanup', spec: { kind: 'cleanup' } },
    })
  })

  it('classifies name and port clashes before generic causes', () => {
    expect(errorCause(RAW)).toBe('nameTaken')
    expect(
      errorCause('Bind for 0.0.0.0:80 failed: port is already allocated'),
    ).toBe('portTaken')
  })

  it('sends a late volume backup to the app with no database button', () => {
    const items: AttentionItem[] = [
      {
        id: 'backup_overdue:web/data',
        kind: 'backup_overdue',
        severity: 'warning',
        title: 'Backup of web/data is overdue',
        detail: 'late',
        target: { kind: 'path', to: '/apps/web' },
      },
    ]
    const specs = attentionToSuggestions(items, i18next.t)
    expect(specs[0]?.actions.map((a) => a.spec.kind)).toEqual([
      'path',
      'ask-ai',
    ])
    expect(buildProblems(items, specs)[0]?.resource).toBe('app')
  })
})

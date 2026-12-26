import { describe, expect, it } from 'vitest'
import {
  bucketNameProblem,
  databaseNameProblem,
  formNameProblem,
  modelKeyNameProblem,
  pipelineNameProblem,
  roleNameProblem,
  sourceNameProblem,
  tagNameProblem,
  hostProblem,
  sshUserProblem,
} from './formChecks'
import { scheduleSchema } from './cronSchedule'

describe('databaseNameProblem', () => {
  it.each([
    ['', null],
    ['main-copy', null],
    ['main-pr-4', null],
    ['Main', 'dbName.format'],
    ['a'.repeat(64), 'dbName.format'],
    ['x--canary', 'dbName.canary'],
    ['main', 'dbName.same'],
    ['other', 'dbName.taken'],
  ])('%s', (name, want) => {
    expect(databaseNameProblem(name, 'main', ['main', 'other'])).toBe(want)
  })
})

describe('roleNameProblem', () => {
  it.each([
    ['reporting_1', null],
    ['ab', 'role.length'],
    ['1abc', 'role.format'],
    ['pg_read', 'role.prefix'],
    ['tmp_read', 'role.prefix'],
    ['postgres', 'role.reserved'],
    ['shop', 'role.reserved'],
    ['taken_one', 'role.taken'],
  ])('%s', (name, want) => {
    expect(roleNameProblem(name, 'shop', ['taken_one'])).toBe(want)
  })
})

describe('formNameProblem', () => {
  it('checks shape and duplicates', () => {
    expect(formNameProblem('contact', [])).toBeNull()
    expect(formNameProblem('-x', [])).toBe('form.format')
    expect(formNameProblem('contact', ['contact'])).toBe('form.taken')
  })
})

describe('shape checks', () => {
  it.each([
    [tagNameProblem, 'team:web/api', 'Team Web'],
    [bucketNameProblem, 'my-files', 'a'],
    [pipelineNameProblem, 'Build_1', 'my pipeline'],
    [modelKeyNameProblem, 'ci.runner_1', 'ci runner'],
    [sourceNameProblem, 'acme-templates', 'acme-'],
  ])('%#', (check, good, bad) => {
    expect(check('')).toBeNull()
    expect(check(good)).toBeNull()
    expect(check(bad)).toMatch(/\.format$/)
  })
})

describe('custom cron values', () => {
  const ok = (customCron: string) =>
    scheduleSchema.safeParse({
      targetId: 't',
      frequency: 'custom',
      time: '03:00',
      weekday: '0',
      customCron,
      retain: '0',
      retainDays: '0',
    }).success

  it('accepts what the server parses', () => {
    for (const expr of ['*/15 2-4 1,15 * 7', '@daily', '0 0 30 2 *']) {
      expect(ok(expr)).toBe(true)
    }
  })

  it('rejects out of range values and bad steps', () => {
    for (const expr of ['99 * * * *', '* 24 * * *', '*/0 * * * *']) {
      expect(ok(expr)).toBe(false)
    }
  })
})

describe('host checks', () => {
  it('flags pasted URLs, user@ and ports but keeps IPv6', () => {
    expect(hostProblem('ssh://a.example.com')).toBe('host.url')
    expect(hostProblem('root@192.0.2.1')).toBe('host.user')
    expect(hostProblem('a.example.com:22')).toBe('host.port')
    expect(hostProblem('2001:db8::1')).toBeNull()
    expect(sshUserProblem('a b')).toBe('sshUser.format')
    expect(sshUserProblem('ubuntu')).toBeNull()
  })
})

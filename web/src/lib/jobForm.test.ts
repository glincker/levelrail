import { describe, expect, it } from 'vitest'
import { DEFAULT_JOB_VALUES, toFormValues, toRequest } from './jobForm'
import type { ScheduledTask } from '../types/scheduledTasks'

function task(command: string[]): ScheduledTask {
  return {
    id: 'sct_1',
    service_name: 'demo-app',
    mode: 'fresh',
    command,
    schedule: '0 3 * * *',
    enabled: true,
    concurrency_policy: 'forbid',
    consecutive_failures: 0,
    created_at: '2026-01-01T00:00:00Z',
    updated_at: '2026-01-01T00:00:00Z',
  }
}

describe('job command round trip', () => {
  it.each([
    [['python', 'send.py', '--subject', 'Weekly report']],
    [['/bin/sh', '-c', 'echo a && echo b']],
    [['sh', '-c', 'echo a\necho b\n']],
  ])('sends an untouched %j as stored', (command) => {
    const stored = task(command)
    expect(toRequest(toFormValues(stored), stored).command).toEqual(command)
  })

  it('shows a /bin/sh script bare and sends an edit through sh -c', () => {
    const stored = task(['/bin/sh', '-c', 'echo a'])
    const values = toFormValues(stored)
    expect(values.command).toBe('echo a')
    expect(toRequest({ ...values, command: 'echo b' }, stored).command).toEqual(
      ['sh', '-c', 'echo b'],
    )
  })

  it('wraps a new job command in sh -c', () => {
    const req = toRequest({ ...DEFAULT_JOB_VALUES, command: 'echo hi' })
    expect(req.command).toEqual(['sh', '-c', 'echo hi'])
  })
})

describe('job edit clearing', () => {
  const saved: ScheduledTask = {
    ...task([]),
    mode: 'http',
    name: 'ping',
    max_retries: 3,
    retry_backoff_seconds: 10,
    memory_limit_mb: 256,
    cpu_limit_millis: 500,
    http: {
      path: '/run',
      body: '{}',
      headers: [{ name: 'X-Key', secretRef: 'api-key', prefix: 'Bearer ' }],
    },
  }

  it('sends explicit empties for emptied saved fields', () => {
    const req = toRequest(
      {
        ...toFormValues(saved),
        name: '',
        maxRetries: '',
        retryBackoffSeconds: '',
        memoryLimitMb: '',
        cpuLimitMillis: '',
        httpBody: '',
      },
      saved,
    )
    expect(req).toMatchObject({
      name: '',
      max_retries: 0,
      retry_backoff_seconds: 0,
      memory_limit_mb: 0,
      cpu_limit_millis: 0,
    })
    expect(req.http?.body).toBe('')
  })

  it('sends every header key when a secret becomes a plain value', () => {
    const req = toRequest(
      {
        ...toFormValues(saved),
        httpHeaders: [
          { name: 'X-Key', secretRef: '', value: 'plain', prefix: 'Bearer ' },
        ],
      },
      saved,
    )
    expect(req.http?.headers).toStrictEqual([
      { name: 'X-Key', secretRef: '', value: 'plain', prefix: '' },
    ])
  })

  it('omits empty fields on create', () => {
    const req = toRequest({
      ...DEFAULT_JOB_VALUES,
      mode: 'http',
      httpPath: '/run',
    })
    expect(req.name).toBeUndefined()
    expect(req.max_retries).toBeUndefined()
    expect(req.memory_limit_mb).toBeUndefined()
    expect(req.http?.body).toBeUndefined()
  })
})

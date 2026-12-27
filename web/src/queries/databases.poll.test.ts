import { QueryClient, QueryObserver } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { resolveTierMs } from '../lib/pollTier'
import {
  databaseListQueryOptions,
  databaseStatusQueryOptions,
} from './databases'

function interval(
  options: { queryKey: readonly unknown[]; refetchInterval?: unknown },
  data: unknown,
) {
  const client = new QueryClient()
  client.setQueryData(options.queryKey, data)
  const query = new QueryObserver(client, {
    queryKey: options.queryKey,
    enabled: false,
  }).getCurrentQuery()
  return (options.refetchInterval as (q: typeof query) => number | false)(query)
}

const entry = (label: string, variant: string) => ({
  name: label,
  status: { label, variant },
})

const condition = (Status: string, Reason = '') => ({
  Type: 'Ready',
  Status,
  Reason,
  Message: '',
  LastTransitionTime: '',
})

describe('database polling', () => {
  const list = databaseListQueryOptions()
  const status = databaseStatusQueryOptions('db')

  it('polls fast while something is coming up', () => {
    expect(interval(list, [entry('Provisioning', 'muted')])).toBe(
      resolveTierMs('live'),
    )
    expect(interval(status, [])).toBe(resolveTierMs('live'))
  })

  it('slows down for a failing database', () => {
    expect(interval(list, [entry('Attention needed', 'destructive')])).toBe(
      resolveTierMs('active'),
    )
    expect(interval(status, [condition('False')])).toBe(resolveTierMs('active'))
  })

  it('makes no extra requests once settled', () => {
    expect(
      interval(list, [entry('Healthy', 'success'), entry('Stopped', 'muted')]),
    ).toBe(false)
    expect(interval(status, [condition('True')])).toBe(false)
    expect(interval(status, [condition('Unknown', 'Suspended')])).toBe(false)
  })
})

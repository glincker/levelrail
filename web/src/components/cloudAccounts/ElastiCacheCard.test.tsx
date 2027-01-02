import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { useState } from 'react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { AwsCacheGroup } from '../../queries/cloudElastiCache'
import { ElastiCacheCard } from './ElastiCacheCard'

const mutate = vi.fn()
let groups: AwsCacheGroup[] = []
let clusters: unknown[] = []

vi.mock('../../queries/cloudElastiCache', () => ({
  useAwsCacheGroups: () => ({ isPending: false, error: null, data: groups }),
  useAwsCacheClusters: () => ({
    isPending: false,
    error: null,
    data: clusters,
  }),
  // Stays pending after the first call, like an unresolved request.
  useAwsCacheAction: () => {
    const [isPending, setPending] = useState(false)
    return {
      mutate: (v: unknown) => {
        mutate(v)
        setPending(true)
      },
      isPending,
      reset: () => {
        setPending(false)
      },
      isError: false,
      error: null,
    }
  },
}))

const base: AwsCacheGroup = {
  id: 'rg1',
  status: 'available',
  node_type: 'cache.t4g.micro',
  primary_endpoint: 'h',
  port: 6379,
  members: [],
  managed: true,
}

beforeEach(() => {
  mutate.mockReset()
  clusters = []
})

describe('ElastiCacheCard', () => {
  it('offers snapshot, and delete only for root, on a managed group', async () => {
    groups = [base]
    const { rerender } = render(<ElastiCacheCard id="a" canDelete={false} />)
    await userEvent.click(
      screen.getByRole('button', { name: 'services.elasticache.snapshot' }),
    )
    expect(mutate).toHaveBeenCalledWith({ kind: 'snapshot', id: 'rg1' })
    expect(
      screen.queryByRole('button', { name: 'services.elasticache.delete' }),
    ).toBeNull()
    rerender(<ElastiCacheCard id="a" canDelete />)
    expect(
      screen.getByRole('button', { name: 'services.elasticache.delete' }),
    ).toBeInTheDocument()
  })

  it('sends one snapshot on a double click', async () => {
    groups = [base]
    render(<ElastiCacheCard id="a" canDelete={false} />)
    const button = screen.getByRole('button', {
      name: 'services.elasticache.snapshot',
    })
    await userEvent.click(button)
    await userEvent.click(button)
    expect(button).toBeDisabled()
    expect(mutate).toHaveBeenCalledTimes(1)
  })

  it('reboots a cache node only after confirming', async () => {
    groups = []
    clusters = [{ ...base, id: 'node1', engine: 'redis' }]
    render(<ElastiCacheCard id="a" canDelete={false} />)
    await userEvent.click(
      screen.getByRole('button', { name: 'services.elasticache.reboot' }),
    )
    expect(mutate).not.toHaveBeenCalled()
    await userEvent.click(
      screen
        .getAllByRole('button', { name: 'services.elasticache.reboot' })
        .at(-1) as HTMLElement,
    )
    expect(mutate).toHaveBeenCalledWith({ kind: 'reboot', id: 'node1' })
  })

  it('offers no change on an unmanaged group', () => {
    groups = [{ ...base, managed: false }]
    render(<ElastiCacheCard id="a" canDelete />)
    expect(
      screen.queryByRole('button', { name: 'services.elasticache.snapshot' }),
    ).toBeNull()
  })
})

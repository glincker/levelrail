import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { DeployStrategyEditor } from './DeployStrategyEditor'
import { createTestQueryClient } from '@/test/testQueryClient'

const guard = vi.hoisted(() => vi.fn<(dirty: boolean) => null>(() => null))
vi.mock('../hooks/useUnsavedGuard', () => ({ useUnsavedGuard: guard }))

describe('DeployStrategyEditor', () => {
  it('guards an edited replica count', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('null', { status: 200 }))),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <DeployStrategyEditor
          app={{
            name: 'demo-app',
            image: 'demo-app:latest',
            port: 3000,
            strategy: 'rolling',
            replicas: 1,
            bind_address: 'private',
            suspended: false,
            env_dirty: false,
          }}
        />
      </QueryClientProvider>,
    )
    expect(guard).toHaveBeenLastCalledWith(false)
    await userEvent.setup().type(screen.getByLabelText('Replicas'), '2')
    expect(guard).toHaveBeenLastCalledWith(true)
  })
})

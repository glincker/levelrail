import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../../test/NewSurfacesProviders'
import { FunctionVersionsTab } from './FunctionVersionsTab'

const mutate = vi.hoisted(() => vi.fn())

vi.mock('@tanstack/react-router', () => ({
  Link: ({ params }: { params: { deployId: string } }) => (
    <a href={`/logs/${params.deployId}`}>log</a>
  ),
}))
vi.mock('../../queries/functionControls', () => ({
  functionControlKeys: { versions: (n: string) => ['versions', n] },
  useFunctionVersions: () => ({
    isPending: false,
    data: [
      {
        deploy_id: 'd1',
        image: 'img:1',
        status: 'succeeded',
        started_at: '2026-01-01T00:00:00Z',
        live: false,
        rollbackable: true,
      },
    ],
  }),
}))
vi.mock('../../queries/deployControl', () => ({
  useRollbackToDeploy: () => ({ isPending: false, mutate }),
}))
vi.mock('../../queries/publishLock', () => ({
  usePublishLockActions: () => ({
    rollbackAndLock: { isPending: false, mutate: vi.fn() },
  }),
}))

describe('FunctionVersionsTab', () => {
  it('links the deploy log and rolls back only after a confirm', async () => {
    render(
      <NewSurfacesProviders>
        <FunctionVersionsTab name="fn" />
      </NewSurfacesProviders>,
    )
    expect((await screen.findByRole('link')).getAttribute('href')).toBe(
      '/logs/d1',
    )
    fireEvent.click(screen.getByRole('button', { name: /roll back/i }))
    expect(mutate).not.toHaveBeenCalled()
    const buttons = await screen.findAllByRole('button', { name: /roll back/i })
    fireEvent.click(buttons[buttons.length - 1] as HTMLElement)
    expect(mutate).toHaveBeenCalledWith(
      { deployId: 'd1', confirm: true },
      expect.anything(),
    )
  })
})

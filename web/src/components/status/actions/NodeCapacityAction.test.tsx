import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { NodeCapacityAction } from './NodeCapacityAction'
import { FIX_ACTIONS } from './registry'
import type { FixActionProps } from './shared'

const push = vi.fn()
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<object>()),
  useRouter: () => ({ history: { push } }),
}))
vi.mock('@/components/LazyCleanUpDockerDialog', () => ({
  LazyCleanUpDockerDialog: () => <button type="button">cleanup preview</button>,
}))

function renderRow(subject: string, nodeId: string, cause: string) {
  const props = {
    item: {},
    feed: {
      kind: 'node_capacity',
      subject,
      params: { node_id: nodeId, cause },
    },
  } as unknown as FixActionProps
  renderWithQueryI18n(<NodeCapacityAction {...props} />)
}

describe('NodeCapacityAction', () => {
  beforeEach(() => {
    push.mockClear()
  })

  it('is registered for node_capacity', () => {
    expect(FIX_ACTIONS.node_capacity).toBe(NodeCapacityAction)
  })

  it.each(['disk', 'inodes'])(
    'offers the cleanup preview for %s on this server',
    async (cause) => {
      renderRow('local', 'local', cause)
      expect(
        await screen.findByRole('button', { name: 'cleanup preview' }),
      ).toBeInTheDocument()
    },
  )

  it.each([
    ['local', 'local', 'memory'],
    ['edge', 'node-2', 'disk'],
  ])('opens the server page of %s for %s %s', async (subject, id, cause) => {
    renderRow(subject, id, cause)
    await userEvent.click(
      await screen.findByRole('button', { name: `Open server ${subject}` }),
    )
    expect(push).toHaveBeenCalledWith(`/nodes/${id}`)
    expect(
      screen.queryByRole('button', { name: 'cleanup preview' }),
    ).not.toBeInTheDocument()
  })
})

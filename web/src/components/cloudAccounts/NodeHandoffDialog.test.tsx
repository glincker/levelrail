import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { NodeHandoffDialog } from './NodeHandoffDialog'

const mutate = vi.fn()
vi.mock('../../queries/nodeHandoff', () => ({
  useReleaseNode: () => ({ mutate, isPending: false, error: null }),
  useClaimProfile: () => ({ mutate: vi.fn(), isPending: false, error: null }),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))

const fakeKeyId = '0'.repeat(16)

describe('NodeHandoffDialog', () => {
  it('keeps release disabled until the node name is typed', async () => {
    render(
      <NodeHandoffDialog
        target={{ mode: 'release', nodeId: 'n1', nodeName: 'edge-1' }}
        onClose={() => undefined}
      />,
    )
    const button = screen.getByRole('button', { name: 'handoff.release' })
    expect(button).toBeDisabled()
    const [toKey, name] = screen.getAllByRole('textbox')
    if (!toKey || !name) throw new Error('inputs missing')
    await userEvent.type(toKey, fakeKeyId)
    await userEvent.type(name, 'edge-1')
    expect(button).toBeEnabled()
    await userEvent.click(button)
    expect(mutate).toHaveBeenCalledWith(
      { nodeId: 'n1', toKeyId: fakeKeyId, confirm: 'edge-1' },
      expect.any(Object),
    )
  })
})

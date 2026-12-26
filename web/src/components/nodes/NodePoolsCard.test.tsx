import { screen } from '@testing-library/react'
import { afterEach, describe, it, vi } from 'vitest'
import { NodePoolsCard } from './NodePoolsCard'
import { expectCallOnlyAfterConfirm, stubApi, writes } from '@/test/confirmGate'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

afterEach(() => vi.unstubAllGlobals())

describe('NodePoolsCard', () => {
  it('asks before it deletes a pool', async () => {
    const fetchMock = stubApi(() => ({
      pools: [{ name: 'ssd', selector: { disk: 'ssd' } }],
    }))
    renderWithQueryI18n(<NodePoolsCard />)
    await expectCallOnlyAfterConfirm(
      await screen.findByRole('button', { name: 'Remove ssd' }),
      'Remove ssd',
      writes(fetchMock),
      'DELETE /api/v1/node-pools/ssd',
    )
  })
})

import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { ApiError } from '../lib/apiError'
import { CommonI18n } from '../test/commonI18n'
import { DeployFreezeCard } from './DeployFreezeCard'

type FreezeState = {
  isPending: boolean
  isError: boolean
  data?: { windows: []; status: { frozen: boolean } }
  error?: Error
  refetch?: () => void
}
let state: FreezeState
vi.mock('../queries/deployFreeze', () => ({
  useDeployFreezeOptional: () => state,
  useSetDeployFreeze: () => ({ isPending: false, mutate: vi.fn() }),
}))

// HelpLink needs a BrandProvider, which this test does not exercise.
vi.mock('@/components/HelpLink', () => ({ HelpLink: () => null }))

vi.mock('./LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button onClick={onRetry}>retry</button>
  ),
}))

function renderCard() {
  return render(
    <CommonI18n>
      <DeployFreezeCard appName="web" />
    </CommonI18n>,
  )
}

describe('DeployFreezeCard', () => {
  afterEach(cleanup)

  beforeEach(() => {
    state = { isPending: true, isError: false }
  })

  it('shows a card skeleton while pending, never nothing', () => {
    renderCard()
    expect(screen.getByRole('status')).toBeInTheDocument()
  })

  it('swaps the skeleton for the real card once data arrives', () => {
    const view = renderCard()
    state = {
      isPending: false,
      isError: false,
      data: { windows: [], status: { frozen: false } },
    }
    view.rerender(
      <CommonI18n>
        <DeployFreezeCard appName="web" />
      </CommonI18n>,
    )
    expect(screen.queryByRole('status')).toBeNull()
    expect(view.container.querySelector('[data-slot="card"]')).not.toBeNull()
  })

  it('shows a retry when the freeze state cannot be read', async () => {
    const refetch = vi.fn()
    state = {
      isPending: false,
      isError: true,
      error: new Error('boom'),
      refetch,
    }
    renderCard()
    await userEvent.click(screen.getByRole('button', { name: 'retry' }))
    expect(refetch).toHaveBeenCalled()
  })

  it.each([403, 501])('renders nothing on %i', (status) => {
    state = {
      isPending: false,
      isError: true,
      error: new ApiError(status, 'x'),
    }
    const view = renderCard()
    expect(view.container).toBeEmptyDOMElement()
  })
})

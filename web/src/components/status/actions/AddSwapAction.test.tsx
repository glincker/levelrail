import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { Fix } from '@/queries/fixit'
import { AddSwapAction } from './AddSwapAction'

const mocks = vi.hoisted(() => ({ fix: undefined as Fix | undefined }))

vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))
vi.mock('@/queries/fixit', () => ({ useFixForCheck: () => mocks.fix }))
vi.mock('@/components/fixit/FixAction', () => ({
  FixAction: () => <p>swap plan</p>,
}))

describe('AddSwapAction', () => {
  beforeEach(() => {
    mocks.fix = undefined
  })

  it('shows nothing when the swap fix is not failing', () => {
    render(<AddSwapAction />)
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('opens the fix plan from the row', async () => {
    mocks.fix = {} as Fix
    render(<AddSwapAction />)
    expect(screen.queryByText('swap plan')).not.toBeInTheDocument()
    await userEvent.click(screen.getByRole('button'))
    expect(screen.getByText('swap plan')).toBeInTheDocument()
  })
})

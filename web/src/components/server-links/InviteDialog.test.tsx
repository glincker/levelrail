import { render } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { InviteDialog } from './InviteDialog'

let made: { invitation: string; link: { id: string } } | undefined

vi.mock('../../queries/serverLinks', () => ({
  useInviteServerLink: () => ({ mutate: vi.fn(), data: made, error: null }),
}))
vi.mock('./useStepUp', () => ({
  shownError: () => null,
  useStepUp: () => ({ onError: () => () => {}, dialog: null }),
}))

const pressOutside = () =>
  userEvent.click(
    document.querySelector<HTMLElement>('[data-slot="dialog-overlay"]')!,
  )

function renderDialog() {
  const onClose = vi.fn()
  render(
    <AllI18n>
      <InviteDialog onClose={onClose} onCompare={vi.fn()} />
    </AllI18n>,
  )
  return onClose
}

describe('server link InviteDialog outside press', () => {
  beforeEach(() => {
    made = undefined
  })

  it('closes before the invitation is made', async () => {
    const onClose = renderDialog()
    await pressOutside()
    expect(onClose).toHaveBeenCalled()
  })

  it('stays open while the invitation is shown', async () => {
    made = { invitation: 'code-1', link: { id: 'l1' } }
    const onClose = renderDialog()
    await pressOutside()
    expect(onClose).not.toHaveBeenCalled()
  })
})

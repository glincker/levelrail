import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import diskRowFix from '../../../locales/en/diskRowFix.json'
import resilience from '../../../locales/en/resilience.json'
import { FreeSpaceAction } from './FreeSpaceAction'

const free = vi.fn()
const root = vi.fn(() => true)
vi.mock('@/hooks/useIsRoot', () => ({ useIsRoot: () => root() }))
vi.mock('./useRefreshFeed', () => ({ useRefreshFeed: () => vi.fn() }))
vi.mock('@/queries/diskResilience', () => ({
  useDiskResilience: () => ({ data: { free_space_available: true } }),
  useFreeDiskSpace: () => ({
    mutate: free,
    reset: vi.fn(),
    error: null,
    isPending: false,
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { diskRowFix, resilience } },
  initAsync: false,
})

const view = () =>
  render(
    <I18nextProvider i18n={i18n}>
      <FreeSpaceAction />
    </I18nextProvider>,
  )

describe('FreeSpaceAction', () => {
  it('cleans up only after the confirm', async () => {
    view()
    await userEvent.click(
      screen.getByRole('button', { name: 'Free space now' }),
    )
    expect(free).not.toHaveBeenCalled()
    const buttons = screen.getAllByRole('button', { name: 'Free space now' })
    await userEvent.click(buttons[buttons.length - 1] as HTMLElement)
    expect(free).toHaveBeenCalledTimes(1)
  })

  it('offers nothing below root', () => {
    root.mockReturnValue(false)
    view()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})

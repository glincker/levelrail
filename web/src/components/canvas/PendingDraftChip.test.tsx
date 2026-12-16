import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/canvas.json'
import { PendingDraftChip } from './PendingDraftChip'

const discard = vi.fn()
let ops: unknown[] = []

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('@/hooks/use-mobile', () => ({ useIsMobile: () => false }))
vi.mock('../../hooks/useExperimental', () => ({
  useExperimentalFeatures: () => ['canvas'],
}))
vi.mock('../../queries/canvasDraft', () => ({
  useCanvasDraft: () => ({ data: { ops, placements: {}, hash: 'h1' } }),
  useDiscardCanvasDraft: () => ({
    mutate: discard,
    isPending: false,
    error: null,
  }),
}))
vi.mock('./PendingDraftApply', () => ({
  default: () => <div>apply-open</div>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['canvas', 'common'],
  defaultNS: 'canvas',
  resources: { en: { canvas: en, common: {} } },
  interpolation: { escapeValue: false },
})

const view = () =>
  render(
    <I18nextProvider i18n={i18n}>
      <PendingDraftChip projectId="p1" projectName="demo" />
    </I18nextProvider>,
  )

beforeEach(() => {
  discard.mockReset()
  ops = []
})

describe('PendingDraftChip', () => {
  it('renders nothing without ops', () => {
    const { container } = view()
    expect(container.textContent).toBe('')
  })

  it('shows the count and opens the review on Apply', async () => {
    ops = [
      { id: 'op-1', type: 'add-app', name: 'web', image: 'nginx', port: 80 },
    ]
    view()
    expect(screen.getByText('1 pending change')).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: 'Apply' }))
    expect(await screen.findByText('apply-open')).toBeTruthy()
  })

  it('discards only after confirming', async () => {
    ops = [{ id: 'op-1', type: 'remove-app', name: 'web' }]
    view()
    await userEvent.click(screen.getByRole('button', { name: 'Discard draft' }))
    expect(discard).not.toHaveBeenCalled()
    const buttons = await screen.findAllByRole('button', {
      name: 'Discard draft',
    })
    await userEvent.click(buttons[buttons.length - 1]!)
    expect(discard).toHaveBeenCalledWith('p1', expect.anything())
  })
})

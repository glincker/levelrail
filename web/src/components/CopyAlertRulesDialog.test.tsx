import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { CopyAlertRulesDialog } from './CopyAlertRulesDialog'

const canMock = vi.hoisted(() => vi.fn<(ability: string) => boolean>())
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: canMock }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

it('does not post a copy without write', async () => {
  canMock.mockReturnValue(false)
  const fetchMock = vi.fn<
    (url: string, init?: RequestInit) => Promise<Response>
  >(() => Promise.resolve(Response.json([{ name: 'api' }])))
  vi.stubGlobal('fetch', fetchMock)
  const user = userEvent.setup()
  renderWithQueryI18n(<CopyAlertRulesDialog appName="web" />)
  await user.click(screen.getByRole('button', { name: 'Copy to apps' }))
  await user.click(await screen.findByRole('checkbox'))
  const preview = screen.getByRole('button', { name: 'Preview' })
  expect(preview).toHaveAttribute('aria-disabled', 'true')
  await user.click(preview)
  expect(fetchMock.mock.calls.some(([, init]) => init?.method === 'POST')).toBe(
    false,
  )
})

it('says the app list did not load and retries', async () => {
  const fetchMock = vi.fn(() =>
    Promise.resolve(new Response('{}', { status: 500 })),
  )
  vi.stubGlobal('fetch', fetchMock)
  const user = userEvent.setup()
  renderWithQueryI18n(<CopyAlertRulesDialog appName="web" />)
  await user.click(screen.getByRole('button', { name: 'Copy to apps' }))
  const retry = await screen.findByRole('button', { name: 'Retry' })
  const before = fetchMock.mock.calls.length
  await user.click(retry)
  await waitFor(() => {
    expect(fetchMock.mock.calls.length).toBeGreaterThan(before)
  })
})

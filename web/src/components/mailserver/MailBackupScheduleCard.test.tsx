import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/mailServer.json'
import { MailBackupScheduleCard } from './MailBackupScheduleCard'

vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))

const schedule = {
  app: 'mail',
  enabled: true,
  cron: '0 3 * * *',
  keep: 7,
  max_keep: 365,
  next_run_at: '2026-01-02T03:00:00Z',
}

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { mailServer: en } },
  interpolation: { escapeValue: false },
})

afterEach(() => vi.unstubAllGlobals())

describe('MailBackupScheduleCard', () => {
  it('shows the next run and saves the keep count', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(new Response(JSON.stringify(schedule), { status: 200 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <MailBackupScheduleCard app="mail" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(await screen.findByText(/^Next backup /)).toBeInTheDocument()
    const keep = screen.getByLabelText('Backups to keep')
    await userEvent.clear(keep)
    await userEvent.type(keep, '3')
    await userEvent.click(screen.getByRole('button', { name: 'Save schedule' }))
    await waitFor(() =>
      expect(
        fetchMock.mock.calls.some(
          ([, init]) =>
            init?.method === 'PUT' &&
            typeof init.body === 'string' &&
            init.body.includes('"keep":3'),
        ),
      ).toBe(true),
    )
  })
})

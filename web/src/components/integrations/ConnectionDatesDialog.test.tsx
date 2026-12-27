import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import en from '../../locales/en/integrations.json'
import type { Connection } from '../../types/connections'
import { ConnectionDatesDialog } from './ConnectionDatesDialog'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['integrations'],
  defaultNS: 'integrations',
  resources: { en: { integrations: en } },
  interpolation: { escapeValue: false },
})

const conn: Connection = {
  ref: 'dns:1',
  kind: 'dns',
  provider: 'cloudflare',
  label: 'Zone token',
  auth_method: 'token',
  capabilities: [],
  bound_count: 0,
  scope_type: 'org',
  scope_id: 'acme',
  health: 'ok',
  expiring_soon: false,
  expires_at: '2027-01-05T12:00:00Z',
}

afterEach(() => {
  vi.unstubAllGlobals()
})

it('clears a date and sends the scope of the row', async () => {
  const fetchMock = vi.fn<
    (url: string, init?: RequestInit) => Promise<Response>
  >(() => Promise.resolve(new Response(JSON.stringify(conn))))
  vi.stubGlobal('fetch', fetchMock)
  const onClose = vi.fn()
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={i18n}>
        <ConnectionDatesDialog conn={conn} onClose={onClose} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  await userEvent.click(
    screen.getByRole('button', { name: `Clear ${en.dates.expires}` }),
  )
  await userEvent.click(screen.getByRole('button', { name: en.dates.save }))
  await waitFor(() => expect(onClose).toHaveBeenCalled())
  expect(JSON.parse(fetchMock.mock.calls[0]?.[1]?.body as string)).toEqual({
    scope_type: 'org',
    scope_id: 'acme',
    expires_at: '',
  })
})

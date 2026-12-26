import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/mailServer.json'
import { MailMailboxes } from './MailMailboxes'

vi.mock('../env/StepUpDialog', () => ({ StepUpDialog: () => null }))
vi.mock('../../hooks/useCanWriteSensitive', () => ({
  useCanWriteSensitive: () => true,
}))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('./MailWebmailButton', () => ({ MailWebmailButton: () => null }))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { mailServer: en } },
  defaultNS: 'mailServer',
  interpolation: { escapeValue: false },
})

const box = {
  address: 'jo@example.com',
  domain: 'example.com',
  localpart: 'jo',
  team_id: 't1',
  suspended: false,
  suspend_pending: false,
  created_at: '2026-10-01T00:00:00Z',
}

function mockApi(aliasStatus = 200) {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    const json = (b: unknown, status = 200) =>
      Promise.resolve(new Response(JSON.stringify(b), { status }))
    if (init?.method === 'DELETE')
      return Promise.resolve(new Response(null, { status: 204 }))
    if (url.includes('/mail/aliases'))
      return aliasStatus === 200
        ? json([{ address: 'team@example.com', targets: [box.address] }])
        : json({ error: 'engine down' }, aliasStatus)
    if (url.endsWith('/mail/mailboxes')) return json([box])
    if (url.includes('/api/v1/teams') || url.includes('/api/v1/users'))
      return json([])
    return json({})
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

async function openSheet() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <I18nextProvider i18n={i18n}>
        <MailMailboxes domains={[]} adding={false} onAdding={() => {}} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  await userEvent.click(
    await screen.findByRole('button', { name: 'Details: jo@example.com' }),
  )
}

const deletes = (f: ReturnType<typeof mockApi>) =>
  f.mock.calls.filter((c) => c[1]?.method === 'DELETE')

afterEach(() => vi.unstubAllGlobals())

describe('Mailbox gaps', () => {
  it('asks before removing an alias', async () => {
    const f = mockApi()
    await openSheet()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Remove team@example.com' }),
    )
    expect(deletes(f)).toHaveLength(0)
    await userEvent.click(screen.getByRole('button', { name: 'Remove' }))
    await waitFor(() => expect(deletes(f)).toHaveLength(1))
  })

  it('deletes stored mail only when the box is ticked', async () => {
    const f = mockApi()
    await openSheet()
    await userEvent.click(
      screen.getByRole('button', { name: 'Delete jo@example.com' }),
    )
    expect(
      await screen.findByText('Aliases that forward here: team@example.com'),
    ).toBeTruthy()
    await userEvent.click(screen.getByRole('checkbox'))
    await userEvent.type(screen.getByLabelText(/to confirm/), box.address)
    await userEvent.click(screen.getByRole('button', { name: 'Delete' }))
    await waitFor(() => expect(deletes(f)).toHaveLength(1))
    expect(JSON.parse(deletes(f)[0]?.[1]?.body as string)).toEqual({
      confirm: box.address,
      delete_mail: true,
    })
  })

  it('shows a load error, not an empty alias list', async () => {
    mockApi(502)
    await openSheet()
    expect((await screen.findByRole('alert')).textContent).toContain(
      'Could not load aliases',
    )
    expect(screen.queryByText(en.aliases.empty)).toBeNull()
  })
})

import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { ReactElement } from 'react'
import mailEn from '../locales/en/mail.json'
import signInEn from '../locales/en/signIn.json'
import accessEn from '../locales/en/databaseAccess.json'
import sshKeysEn from '../locales/en/sshKeys.json'
import functionsEn from '../locales/en/functions.json'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { TempAccessCard } from './databaseAccess/TempAccessCard'
import { TrustedDevicesList } from './SignInSecurityCards'
import { SuppressionCard } from './mail/SuppressionCard'
import { PendingJoinTokensCard } from './nodes/PendingJoinTokensCard'
import { PendingPairingsCard } from './settings/PendingPairingsCard'
import { AgentSignInRequestsCard } from './agents/AgentSignInRequestsCard'
import { RecentlyDeletedCard } from './apps/RecentlyDeletedCard'
import { SshKeysPage } from './settings/SshKeysPage'
import { FunctionVersionsTab } from './functions/FunctionVersionsTab'
import { LiveDatabaseLogViewer } from './LiveDatabaseLogViewer'
import { LiveModelLogViewer } from './LiveModelLogViewer'
import { StatusWebhooksPanel } from './StatusWebhooksPanel'

const stream = vi.hoisted(() => ({ state: 'error', retry: vi.fn() }))
vi.mock('../hooks/useLogStream', () => ({
  useLogStream: () => ({
    lines: [],
    connectionState: stream.state,
    isPaused: false,
    pause: vi.fn(),
    resume: vi.fn(),
    retry: stream.retry,
  }),
}))
vi.mock('./LogTerminal', () => ({ LogTerminal: () => null }))

afterEach(() => vi.unstubAllGlobals())

function failWith(status: number) {
  const fetchFn = vi.fn(() =>
    Promise.resolve(Response.json({ error: 'boom' }, { status })),
  )
  vi.stubGlobal('fetch', fetchFn)
  return fetchFn
}

const cases: [string, ReactElement, string | null][] = [
  [
    'temporary logins',
    <TempAccessCard key="t" databaseName="db" onCredential={() => {}} />,
    accessEn.temp.emptyActive,
  ],
  ['trusted devices', <TrustedDevicesList key="d" />, signInEn.devices.empty],
  [
    'suppressions',
    <SuppressionCard key="s" />,
    mailEn.audiences.suppressions.empty,
  ],
  ['join tokens', <PendingJoinTokensCard key="j" />, null],
  ['pairings', <PendingPairingsCard key="p" />, null],
  ['agent sign-ins', <AgentSignInRequestsCard key="a" />, null],
  ['recently deleted', <RecentlyDeletedCard key="r" />, null],
  ['ssh keys', <SshKeysPage key="k" />, sshKeysEn.empty],
  [
    'function versions',
    <FunctionVersionsTab key="f" name="fn" />,
    functionsEn.detail.versions.empty,
  ],
]

describe('failed loads', () => {
  it.each(cases)('%s shows the error and retry', async (_, ui, emptyText) => {
    failWith(500)
    renderWithQueryI18n(ui)
    expect(await screen.findByTestId('api-error-alert')).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeVisible()
    if (emptyText) expect(screen.queryByText(emptyText)).toBeNull()
  })

  it.each([401, 403, 404, 501])(
    'a hidden card stays hidden on %i',
    async (status) => {
      const fetchFn = failWith(status)
      const { container } = renderWithQueryI18n(<PendingPairingsCard />)
      await vi.waitFor(() => expect(fetchFn).toHaveBeenCalled())
      await new Promise((r) => setTimeout(r, 0))
      expect(container).toBeEmptyDOMElement()
    },
  )
})

describe('failed delivery log', () => {
  it('shows the error instead of saying nothing was sent', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((input: string) => {
        if (input.endsWith('/deliveries')) {
          return Promise.resolve(
            Response.json({ error: 'boom' }, { status: 500 }),
          )
        }
        if (input.includes('/field-descriptors/')) {
          return Promise.resolve(Response.json({ name: 'x', fields: [] }))
        }
        return Promise.resolve(
          Response.json([
            {
              id: 'swh_1',
              url: 'https://example.com/hook',
              label: '',
              events: [],
              paused: false,
              consecutive_failures: 0,
              created_at: '2026-10-30T00:00:00Z',
            },
          ]),
        )
      }),
    )
    renderWithQueryI18n(<StatusWebhooksPanel />)
    await userEvent.click(await screen.findByRole('button', { name: 'Log' }))
    expect(await screen.findByTestId('api-error-alert')).toBeInTheDocument()
    expect(screen.queryByText('No deliveries yet.')).toBeNull()
  })
})

describe.each([
  ['database', <LiveDatabaseLogViewer key="d" databaseName="db" />],
  ['model', <LiveModelLogViewer key="m" modelName="m" />],
])('%s live logs', (_, ui) => {
  it('offers reconnect only when the stream failed', async () => {
    stream.state = 'error'
    const failed = renderWithQueryI18n(ui)
    await userEvent.click(screen.getByRole('button', { name: 'Reconnect now' }))
    expect(stream.retry).toHaveBeenCalled()
    failed.unmount()
    stream.state = 'open'
    renderWithQueryI18n(ui)
    expect(screen.queryByRole('button', { name: 'Reconnect now' })).toBeNull()
  })
})

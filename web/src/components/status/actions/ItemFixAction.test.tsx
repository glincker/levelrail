import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AttentionItem } from '@/lib/attention'
import { attentionFeedKeys } from '@/queries/attentionFeed'
import type { AttentionFeedItem } from '@/queries/attentionFeed'
import en from '../../../locales/en/statusFix.json'
import { ItemFixAction } from './ItemFixAction'

const can = vi.fn(() => true)
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can }),
}))

const sendTest = vi.fn()
const testError = vi.fn<() => Error | null>(() => null)
vi.mock('@/queries/notificationChannels', () => ({
  useTestExistingNotificationChannel: () => ({
    mutate: sendTest,
    error: testError(),
    isPending: false,
    isSuccess: false,
  }),
}))

const updateAgent = vi.fn()
vi.mock('@/queries/nodeInsight', () => ({
  useUpdateAgentAnyway: () => ({
    mutate: updateAgent,
    reset: vi.fn(),
    error: null,
    isPending: false,
    isSuccess: false,
  }),
}))

vi.mock('@/queries/backupCoverage', () => ({
  useBackupCoverage: (enabled: boolean) => ({
    data: enabled
      ? { targets: [], defaults: {}, summary: { scratch: 0 } }
      : undefined,
    error: null,
    isFetching: false,
  }),
}))
vi.mock('@/components/backups/ProtectAllDialog', () => ({
  ProtectAllDialog: ({
    open,
    onOpenChange,
  }: {
    open: boolean
    onOpenChange: (open: boolean) => void
  }) =>
    open ? (
      <button
        type="button"
        onClick={() => {
          onOpenChange(false)
        }}
      >
        plan preview
      </button>
    ) : null,
}))

const composeRun = vi.fn()
vi.mock('@/queries/composeDbBackups', () => ({
  useTriggerComposeDbBackup: () => ({
    mutate: composeRun,
    error: new Error('a backup is already running'),
    isPending: false,
    isSuccess: false,
  }),
}))
const mailRun = vi.fn()
vi.mock('@/queries/mailBackup', () => ({
  useRunMailBackup: () => ({
    mutate: mailRun,
    error: null,
    isPending: false,
    isSuccess: false,
  }),
}))
vi.mock('@/components/eventWebhooks/ResendFailedDialog', () => ({
  ResendFailedDialog: ({ webhookId }: { webhookId: string }) => (
    <p>resend dialog {webhookId}</p>
  ),
}))

const clear = vi.fn()
vi.mock('@/queries/domainMaintenance', () => ({
  useClearDomainMaintenance: () => ({
    mutate: clear,
    reset: vi.fn(),
    error: null,
    isPending: false,
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['statusFix'],
  resources: { en: { statusFix: en } },
  interpolation: { escapeValue: false },
})

function show(
  kind: string,
  subject: string,
  params: Record<string, string> = {},
) {
  const id = `${kind}:${subject}`
  const feed = { id, kind, subject, params } as unknown as AttentionFeedItem
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity } },
  })
  client.setQueryData(attentionFeedKeys.all, {
    items: [feed],
    incomplete: false,
  })
  const item: AttentionItem = {
    id,
    kind,
    severity: 'warning',
    title: subject,
    detail: '',
    target: { kind: 'path', to: '/' },
  }
  return render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <ItemFixAction item={item} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('ItemFixAction', () => {
  afterEach(() => {
    cleanup()
    can.mockReturnValue(true)
    testError.mockReturnValue(null)
    sendTest.mockReset()
    clear.mockReset()
    updateAgent.mockReset()
    composeRun.mockReset()
    mailRun.mockReset()
  })

  it('opens the protect all plan and closes it again', async () => {
    show('backup_unprotected', 'resources', { count: '2' })
    await userEvent.click(screen.getByRole('button', { name: 'Protect all' }))
    await userEvent.click(
      await screen.findByRole('button', { name: 'plan preview' }),
    )
    expect(
      screen.queryByRole('button', { name: 'plan preview' }),
    ).not.toBeInTheDocument()
  })

  it('hides protect all without the ability', () => {
    can.mockReturnValue(false)
    show('backup_unprotected', 'resources')
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('opens the resend dialog for the webhook of the item', async () => {
    show('event_webhook_dead', 'wh1', { name: 'ops' })
    await userEvent.click(
      screen.getByRole('button', { name: 'Resend the failed events of ops' }),
    )
    expect(await screen.findByText('resend dialog wh1')).toBeInTheDocument()
  })

  it('backs up a compose database and shows the refusal', async () => {
    show('service_backup_failed', 'web/db', {
      source: 'compose',
      app: 'web',
      service: 'db',
    })
    await userEvent.click(
      screen.getByRole('button', { name: 'Back up web/db now' }),
    )
    expect(composeRun).toHaveBeenCalledWith(
      { target_id: '' },
      expect.anything(),
    )
    expect(mailRun).not.toHaveBeenCalled()
    expect(screen.getByRole('alert')).toHaveTextContent(
      'a backup is already running',
    )
  })

  it('backs up a mail app through the mail route', async () => {
    show('service_backup_failed', 'mail', { source: 'mail', app: 'mail' })
    await userEvent.click(
      screen.getByRole('button', { name: 'Back up mail now' }),
    )
    expect(mailRun).toHaveBeenCalledTimes(1)
  })

  it('asks before updating the agent of a node', async () => {
    render(
      <I18nextProvider i18n={i18n}>
        <ItemFixAction
          item={{
            id: 'node-agent:n1',
            severity: 'warning',
            title: 'Node a: agent is outdated',
            detail: '',
            target: { kind: 'node', id: 'n1' },
          }}
        />
      </I18nextProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Update agent' }))
    expect(updateAgent).not.toHaveBeenCalled()
    const confirm = screen.getAllByRole('button', { name: 'Update agent' })
    await userEvent.click(confirm[confirm.length - 1]!)
    expect(updateAgent).toHaveBeenCalledWith('n1', expect.anything())
  })

  it('renders nothing for a kind without a fix', () => {
    const { container } = show('invites', 'x')
    expect(container).toBeEmptyDOMElement()
  })

  it('sends a test to the channel id and shows the server error', async () => {
    testError.mockReturnValue(new Error('webhook returned 404'))
    show('notification_channel_failing', 'ch1', { name: 'ops' })
    await userEvent.click(
      screen.getByRole('button', { name: 'Send a test to ops' }),
    )
    expect(sendTest).toHaveBeenCalledWith('ch1', expect.anything())
    expect(screen.getByRole('alert')).toHaveTextContent('webhook returned 404')
  })

  it('hides the fix without the ability', () => {
    can.mockReturnValue(false)
    show('notification_channel_failing', 'ch1')
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('asks before ending maintenance', async () => {
    show('maintenance_long', 'a.test', { app: 'web', domain: 'a.test' })
    await userEvent.click(
      screen.getByRole('button', { name: 'End maintenance on a.test' }),
    )
    expect(clear).not.toHaveBeenCalled()
    await userEvent.click(
      screen.getByRole('button', { name: 'End maintenance' }),
    )
    expect(clear).toHaveBeenCalledTimes(1)
  })

  it('offers no button for a domain without an app', () => {
    show('maintenance_long', 'a.test', { app: '', domain: 'a.test' })
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})

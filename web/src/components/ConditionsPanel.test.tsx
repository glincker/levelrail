import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { DatabasesI18n } from '../test/databasesI18n'
import type { ReconcileCondition } from '../types/deploy'
import { ConditionsPanel } from './ConditionsPanel'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      to,
      ...rest
    }: {
      children?: ReactNode
      to?: string
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={to} {...rest}>
        {children}
      </a>
    ),
  }
})

const ready: ReconcileCondition = {
  Type: 'Ready',
  Status: 'True',
  Reason: 'AlreadyRunning',
  Message: 'container abc is running',
  LastTransitionTime: '2026-10-01T00:00:00Z',
}

const quarantined: ReconcileCondition = {
  ...ready,
  Status: 'False',
  Reason: 'Quarantined',
}

describe('ConditionsPanel', () => {
  it('offers resume only for a quarantined app, and posts to it', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response('{"resumed":1}')),
    )
    vi.stubGlobal('fetch', fetchMock)
    const panel = (conditions: ReconcileCondition[], appName?: string) => (
      <QueryClientProvider client={new QueryClient()}>
        <DatabasesI18n>
          <ConditionsPanel conditions={conditions} appName={appName} />
        </DatabasesI18n>
      </QueryClientProvider>
    )
    const { rerender } = render(panel([quarantined]))
    expect(screen.queryByRole('button')).toBeNull()
    rerender(panel([ready], 'web'))
    expect(screen.queryByRole('button')).toBeNull()
    rerender(panel([quarantined], 'web'))
    fireEvent.click(screen.getByRole('button'))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/apps/web/resume',
        expect.objectContaining({ method: 'POST' }),
      )
    })
    vi.unstubAllGlobals()
  })

  it('shows human copy and keeps the raw condition inside Technical details', () => {
    const { container } = render(
      <DatabasesI18n>
        <ConditionsPanel conditions={[ready]} />
      </DatabasesI18n>,
    )
    expect(screen.getByText('Already running')).toBeInTheDocument()
    expect(screen.getByText('OK')).toBeInTheDocument()
    const details = container.querySelector('details')
    expect(details).not.toBeNull()
    expect(
      within(details as HTMLElement).getByText('Ready: AlreadyRunning (True)'),
    ).toBeInTheDocument()
    expect(screen.queryByText('Ready: AlreadyRunning')).toBeNull()
  })

  it('explains the credentials case with a settings link', () => {
    render(
      <DatabasesI18n>
        <ConditionsPanel
          conditions={[
            {
              ...ready,
              Status: 'False',
              Reason: 'CredentialsNotConfigured',
            },
          ]}
        />
      </DatabasesI18n>,
    )
    expect(screen.getByText('Failing')).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: /Configure it in Settings/ }),
    ).toBeInTheDocument()
  })

  it('shows a failing message outside Technical details', () => {
    const { container } = render(
      <DatabasesI18n>
        <ConditionsPanel
          conditions={[
            {
              ...ready,
              Status: 'False',
              Reason: 'ContainerStartFailed',
              Message: 'port 5432 already in use',
            },
          ]}
        />
      </DatabasesI18n>,
    )
    const message = screen.getByText('port 5432 already in use')
    expect(message.closest('details')).toBeNull()
    expect(container.querySelector('details')).not.toBeNull()
  })

  it('has a real empty state', () => {
    render(
      <DatabasesI18n>
        <ConditionsPanel conditions={[]} />
      </DatabasesI18n>,
    )
    expect(
      screen.getByText('Nothing has been checked yet.'),
    ).toBeInTheDocument()
  })
})

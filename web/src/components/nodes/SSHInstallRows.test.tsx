import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import en from '../../locales/en/serverInstalls.json'
import { nodeKeys } from '../../queries/nodes'
import {
  sshNodeProvisionKeys,
  visibleSSHInstalls,
} from '../../queries/nodeSSHProvision'
import type {
  SSHNodeProvisionResource,
  SSHNodeProvisionStatus,
} from '../../types/nodeSSHProvision'
import { SSHInstallRows } from './SSHInstallRows'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['serverInstalls'],
  defaultNS: 'serverInstalls',
  resources: { en: { serverInstalls: en } },
  interpolation: { escapeValue: false },
})

function row(
  id: string,
  name: string,
  status: SSHNodeProvisionStatus,
): SSHNodeProvisionResource {
  return {
    id,
    name,
    status,
    role: 'general',
    failure_reason: status === 'failed' ? 'ssh refused' : undefined,
    host_key_verified: true,
    created_at: '2026-10-01T00:00:00Z',
    updated_at: '2026-10-01T00:00:00Z',
  }
}

describe('visibleSSHInstalls', () => {
  it('keeps the newest unfinished or failed row per name without a server', () => {
    const rows = [
      row('a', 'web', 'failed'),
      row('b', 'web', 'failed'),
      row('c', 'db', 'ready'),
      row('d', 'db', 'failed'),
      row('e', 'taken', 'failed'),
      row('f', 'new', 'installing'),
    ]
    expect(
      visibleSSHInstalls(rows, new Set(['taken'])).map((r) => r.id),
    ).toEqual(['a', 'f'])
  })
})

describe('SSHInstallRows', () => {
  it('shows the failure reason and offers to try again', () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    })
    client.setQueryData(sshNodeProvisionKeys.list(), [
      row('a', 'web', 'failed'),
    ])
    client.setQueryData(nodeKeys.list(), [])
    render(
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <SSHInstallRows />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(screen.getByText('Reason: ssh refused')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Try again' }),
    ).toBeInTheDocument()

    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    expect(screen.queryByText('Reason: ssh refused')).not.toBeInTheDocument()
    expect(window.localStorage.getItem('ssh-installs-dismissed')).toBe('["a"]')
    window.localStorage.clear()
  })

  it('shows a failed install log without opening anything', () => {
    const client = new QueryClient({
      defaultOptions: { queries: { retry: false, staleTime: Infinity } },
    })
    client.setQueryData(sshNodeProvisionKeys.list(), [
      { ...row('a', 'web', 'failed'), log: 'dial tcp: refused' },
    ])
    client.setQueryData(nodeKeys.list(), [])
    render(
      <QueryClientProvider client={client}>
        <I18nextProvider i18n={i18n}>
          <SSHInstallRows />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(screen.getByText('dial tcp: refused')).toBeVisible()
  })
})

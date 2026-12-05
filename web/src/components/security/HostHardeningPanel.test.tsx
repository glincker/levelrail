import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import '../../i18n'
import { securityKeys, type HostHardening } from '../../queries/securityCenter'
import { HostHardeningPanel } from './HostHardeningPanel'

function show(data: HostHardening) {
  const client = new QueryClient({
    defaultOptions: { queries: { staleTime: Infinity, retry: false } },
  })
  client.setQueryData(securityKeys.host, data)
  render(
    <QueryClientProvider client={client}>
      <HostHardeningPanel />
    </QueryClientProvider>,
  )
}

describe('HostHardeningPanel', () => {
  it('shows verdicts, the lockout warning and the steps', async () => {
    show({
      available: true,
      report: {
        checks: [
          { id: 'ssh_password_login', status: 'fail' },
          { id: 'ssh_root_login', status: 'unknown', reason: 'no_access' },
        ],
      },
      plan: {
        lockout_risk: true,
        steps: [
          {
            id: 'ssh_backup',
            check: 'ssh',
            title: 'x',
            commands: ['sudo cp -a /etc/ssh /root/b'],
          },
        ],
      },
    })
    expect(await screen.findByRole('alert')).toBeTruthy()
    expect(screen.getByText('A configuration file cannot be read')).toBeTruthy()
    expect(screen.getByText('Back up the SSH configuration')).toBeTruthy()
  })

  it('says when the checks are unavailable', async () => {
    show({ available: false })
    expect(
      await screen.findByText(
        'Server checks are not available on this install.',
      ),
    ).toBeTruthy()
  })
})

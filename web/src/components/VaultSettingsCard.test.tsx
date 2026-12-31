import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { VaultSettingsCard } from './VaultSettingsCard'
import type { VaultSettings } from '../queries/vault'

const settings: VaultSettings = {
  enabled: true,
  address: 'http://10.0.0.5:8200',
  auth_method: 'token',
  mount_path: 'secret',
  has_credential: true,
}

function renderCard(s: VaultSettings) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <VaultSettingsCard settings={s} />
    </QueryClientProvider>,
  )
}

describe('VaultSettingsCard disconnect', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('sends nothing until confirmed', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(new Response(null, { status: 204 })))
    vi.stubGlobal('fetch', fetchMock)
    renderCard(settings)

    fireEvent.click(
      screen.getByRole('button', { name: 'vaultCard.disconnect' }),
    )
    expect(fetchMock).not.toHaveBeenCalled()
    fireEvent.click(
      screen.getByRole('button', { name: 'vaultDisconnect.confirm' }),
    )
    await waitFor(() => {
      expect(fetchMock.mock.calls[0]?.[1]?.method).toBe('DELETE')
    })
  })
})

describe('VaultSettingsCard warnings', () => {
  it('shows a warning banner when the server reports warnings', () => {
    renderCard({ ...settings, warnings: ['plain http to a private address'] })
    expect(screen.getByText('secretBackend.warningsTitle')).toBeTruthy()
    expect(screen.getByText('plain http to a private address')).toBeTruthy()
  })

  it('shows no banner when warnings are empty or missing', () => {
    renderCard({ ...settings, warnings: [] })
    renderCard(settings)
    expect(screen.queryByText('secretBackend.warningsTitle')).toBeNull()
  })
})

import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { secretExpiryState } from '../../lib/secretExpiry'
import { SecretExpiryControl } from './SecretExpiryControl'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('secretExpiryState', () => {
  const now = Date.parse('2026-12-13T00:00:00Z')
  it('classifies by the warning window', () => {
    expect(secretExpiryState(undefined, 14, now)).toBe('none')
    expect(secretExpiryState('2026-12-01T00:00:00Z', 14, now)).toBe('expired')
    expect(secretExpiryState('2026-12-20T00:00:00Z', 14, now)).toBe('soon')
    expect(secretExpiryState('2027-03-01T00:00:00Z', 14, now)).toBe('ok')
    expect(secretExpiryState('2026-12-20T00:00:00Z', undefined, now)).toBe('ok')
  })
})

describe('SecretExpiryControl', () => {
  it('sets an expiry with PUT', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response(null, { status: 204 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <SecretExpiryControl appName="web" secretKey="API_KEY" canEdit />,
    )
    const user = userEvent.setup()
    fireEvent.change(screen.getByLabelText('Expiry date for API_KEY'), {
      target: { value: '2099-01-01' },
    })
    await user.click(screen.getByRole('button', { name: 'Set expiry' }))
    expect(fetchMock).toHaveBeenCalledWith(
      '/api/v1/apps/web/secrets/API_KEY/expiry',
      expect.objectContaining({
        method: 'PUT',
        body: JSON.stringify({ expires_at: '2099-01-01' }),
      }),
    )
  })

  it('shows expired state and hides editing without write', () => {
    renderWithQueryI18n(
      <SecretExpiryControl
        appName="web"
        secretKey="K"
        expiresAt="2020-01-01T00:00:00Z"
        warnDays={14}
        canEdit={false}
      />,
    )
    expect(screen.getByText(/Expired/)).toBeVisible()
    expect(screen.queryByRole('button', { name: 'Set expiry' })).toBeNull()
  })
})

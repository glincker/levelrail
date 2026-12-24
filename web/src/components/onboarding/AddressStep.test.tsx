import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import AddressStep from './AddressStep'
import { Wrap } from './onboardingTestKit'

vi.mock('../CloudflareTunnelCard', () => ({
  CloudflareTunnelCard: () => null,
}))
vi.mock('../EnableHttpsCard', () => ({ EnableHttpsCard: () => null }))

afterEach(() => vi.unstubAllGlobals())

describe('AddressStep', () => {
  it('defaults to the tunnel behind NAT and keeps the user choice', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          Response.json(
            url.includes('server-address')
              ? { behind_nat: true }
              : { state: 'off' },
          ),
        ),
      ),
    )
    render(
      <Wrap>
        <AddressStep />
      </Wrap>,
    )
    const tunnel = await screen.findByRole('radio', { name: /Cloudflare/ })
    expect(tunnel.getAttribute('aria-checked')).toBe('true')
    expect(screen.getByText(/behind a router/)).toBeTruthy()

    const domain = screen.getByRole('radio', { name: 'Domain' })
    fireEvent.click(domain)
    expect(domain.getAttribute('aria-checked')).toBe('true')
  })
})

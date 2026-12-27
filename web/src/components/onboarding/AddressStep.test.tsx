import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import AddressStep from './AddressStep'
import { OnboardingFlowContext } from './onboardingContext'
import { flowValue } from './flowValue'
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
        <OnboardingFlowContext.Provider value={flowValue()}>
          <AddressStep />
        </OnboardingFlowContext.Provider>
      </Wrap>,
    )
    const tunnel = await screen.findByRole('radio', { name: /Cloudflare/ })
    expect(tunnel.getAttribute('aria-checked')).toBe('true')
    expect(screen.getByText(/This server is behind a router/)).toBeTruthy()

    const domain = screen.getByRole('radio', { name: /^Domain/ })
    fireEvent.click(domain)
    expect(domain.getAttribute('aria-checked')).toBe('true')
  })

  it('offers the free address only when the server has one', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          Response.json(
            url.includes('server-address')
              ? { behind_nat: false }
              : { state: 'off', suggested_domain: '203-0-113-10.sslip.io' },
          ),
        ),
      ),
    )
    render(
      <Wrap>
        <OnboardingFlowContext.Provider value={flowValue()}>
          <AddressStep />
        </OnboardingFlowContext.Provider>
      </Wrap>,
    )
    fireEvent.click(await screen.findByRole('radio', { name: /^Free address/ }))
    expect(screen.getByText('203-0-113-10.sslip.io')).toBeTruthy()
  })

  it('states the reachability verdict without blocking the choice', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          Response.json(
            url.includes('doctor/reachability')
              ? { verdict: 'carrier_nat', ports: [] }
              : { state: 'off' },
          ),
        ),
      ),
    )
    render(
      <Wrap>
        <OnboardingFlowContext.Provider value={flowValue()}>
          <AddressStep />
        </OnboardingFlowContext.Provider>
      </Wrap>,
    )
    expect(
      await screen.findByText(/verdict\.carrier_nat\.title|Behind carrier NAT/),
    ).toBeTruthy()
    expect(screen.getByRole('radio', { name: /^Domain/ })).toBeTruthy()
  })
})

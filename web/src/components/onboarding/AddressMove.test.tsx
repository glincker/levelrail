import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AddressMove, TunnelMove } from './AddressMove'
import { OnboardingFlowContext } from './onboardingContext'
import { flowValue } from './flowValue'
import { Wrap } from './onboardingTestKit'

const openAddress = vi.hoisted(() => vi.fn<(url: string) => void>())
vi.mock('../../lib/addressHandoff', async (orig) => ({
  ...(await orig<typeof import('../../lib/addressHandoff')>()),
  openAddress,
}))

const ORIGIN = 'https://panel.example.com'
let calls: string[]
let bodies: Record<string, unknown>
let answers: Record<string, () => Response>

function show(origin = ORIGIN) {
  render(
    <Wrap>
      <OnboardingFlowContext.Provider
        value={flowValue({ run: { intent: 'ready' } })}
      >
        <AddressMove origin={origin} stages={[]} onRetry={() => undefined} />
      </OnboardingFlowContext.Provider>
    </Wrap>,
  )
}

beforeEach(() => {
  openAddress.mockReset()
  calls = []
  bodies = {}
  answers = {
    'cloudflare-tunnel/check': () =>
      Response.json({
        hostname: 'panel.example.com',
        result: 'not_cloudflare',
        this_server: true,
      }),
    'me/onboarding': () =>
      Response.json({ state: 'in_progress', current_step: 'address' }),
    'login-links': () =>
      Response.json({ url: 'http://203.0.113.10:8080/login#link=s3cret' }),
    'dashboard-url': () => Response.json({ dashboard_url: '' }),
  }
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const key = Object.keys(answers).find((k) => url.includes(k))
      if (key && init?.method) {
        calls.push(key)
        bodies[key] = JSON.parse(init.body as string)
      }
      return Promise.resolve(
        key ? answers[key]?.() : new Response(null, { status: 404 }),
      )
    }),
  )
})
afterEach(() => vi.unstubAllGlobals())

const go = () =>
  screen.findByRole('button', { name: 'Continue on the new address' })

describe('AddressMove', () => {
  it('saves the step, checks again, then moves with a one-time link', async () => {
    show()
    fireEvent.click(await go())
    await waitFor(() => expect(openAddress).toHaveBeenCalled())
    expect(calls).toEqual([
      'cloudflare-tunnel/check',
      'me/onboarding',
      'cloudflare-tunnel/check',
      'login-links',
    ])
    expect(bodies['login-links']).toMatchObject({ move_session: true })
    const url = new URL(openAddress.mock.calls[0]?.[0] ?? '')
    expect(url.origin).toBe(ORIGIN)
    expect(url.hash).toBe('#link=s3cret')
    expect(url.searchParams.get('redirect')).toBe('/welcome?intent=ready')
  })

  it('stays when the progress could not be saved', async () => {
    answers['me/onboarding'] = () => Response.json({}, { status: 500 })
    show()
    fireEvent.click(await go())
    expect(await screen.findByRole('alert')).toBeTruthy()
    expect(calls).not.toContain('login-links')
    expect(openAddress).not.toHaveBeenCalled()
  })

  it('makes no link once the name leads elsewhere', async () => {
    show()
    const button = await go()
    answers['cloudflare-tunnel/check'] = () =>
      Response.json({ result: 'ok', this_server: false })
    fireEvent.click(button)
    expect(
      await screen.findByText(/Something else answers at this name/),
    ).toBeTruthy()
    expect(calls).not.toContain('login-links')
    expect(openAddress).not.toHaveBeenCalled()
  })

  it('leaves a sign-in by password when the link is refused', async () => {
    answers['login-links'] = () => Response.json({}, { status: 403 })
    show()
    fireEvent.click(await go())
    const link = await screen.findByRole('link', { name: /Open and sign in/ })
    expect(link.getAttribute('href')).toBe(
      `${ORIGIN}/login?redirect=%2Fwelcome%3Fintent%3Dready`,
    )
    expect(openAddress).not.toHaveBeenCalled()
  })

  it('explains a name without DNS and never locks the step', async () => {
    answers['cloudflare-tunnel/check'] = () =>
      Response.json({ result: 'dns_missing', this_server: false })
    show()
    expect(await screen.findByText(/no DNS record for this name/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Check again' })).toBeTruthy()
    expect(screen.getByText(/continue setup here/)).toBeTruthy()
  })

  it('never vouches for another port', async () => {
    show('https://panel.example.com:8443')
    expect(
      await screen.findByRole('link', { name: /Open and sign in/ }),
    ).toBeTruthy()
    expect(calls).toEqual([])
  })

  it('never offers a move to a tunnel route that leads to an app', async () => {
    answers['cloudflare-tunnel/routes'] = () =>
      Response.json({
        routes: [
          { hostname: 'app.example.com', service: 'https://host:443' },
          {
            hostname: 'path.example.com',
            path: '/x',
            service: 'http://host:8080',
          },
        ],
      })
    answers['settings/cloudflare-tunnel'] = () =>
      Response.json({
        enabled: true,
        status: 'connected',
        services: { dashboard: 'http://host:8080', apps: 'https://host:443' },
      })
    render(
      <Wrap>
        <OnboardingFlowContext.Provider value={flowValue()}>
          <TunnelMove />
        </OnboardingFlowContext.Provider>
      </Wrap>,
    )
    expect(
      await screen.findByText(/None of the tunnel hostnames leads/),
    ).toBeTruthy()
    expect(screen.queryByRole('button')).toBeNull()
    expect(calls).toEqual([])
  })

  it('offers to keep the address once setup runs there', async () => {
    show(window.location.origin)
    fireEvent.click(
      await screen.findByRole('button', {
        name: 'Use this address from now on',
      }),
    )
    await waitFor(() => expect(calls).toEqual(['dashboard-url']))
  })
})

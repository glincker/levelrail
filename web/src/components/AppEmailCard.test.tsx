import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { AppEmailCard } from './AppEmailCard'

const isRoot = vi.hoisted(() => ({ value: false }))
vi.mock('../hooks/useIsRoot', () => ({ useIsRoot: () => isRoot.value }))

const attached = {
  attached: true,
  provider_id: 'p1',
  provider_name: 'Relay',
  env_vars: ['SMTP_HOST'],
}

function stubFetch() {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) => {
      const url = input instanceof Request ? input.url : input.toString()
      const body = url.includes('/apps/') ? attached : { providers: [] }
      return Promise.resolve(
        new Response(JSON.stringify(body), {
          status: 200,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    }),
  )
}

describe('AppEmailCard', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('hides detach and test from a non-root account', async () => {
    isRoot.value = false
    stubFetch()
    renderWithQueryI18n(<AppEmailCard appName="web" />)
    expect(await screen.findByText(/Only a root account/)).toBeTruthy()
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('offers them to a root account', async () => {
    isRoot.value = true
    stubFetch()
    renderWithQueryI18n(<AppEmailCard appName="web" />)
    expect(
      await screen.findByRole('button', { name: 'Send test email' }),
    ).toBeTruthy()
  })

  it('offers a retry when the email setup fails to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(JSON.stringify({ error: 'boom' }), { status: 500 }),
        ),
      ),
    )
    renderWithQueryI18n(<AppEmailCard appName="web" />)
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeTruthy()
  })
})

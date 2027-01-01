import { act, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { MAX_POLLS, POLL_INTERVAL_MS } from '../lib/proxyIntegration'
import {
  jsonResponse,
  proxyDomain,
  proxyIntegration,
  renderWithProviders,
  stubFetch,
} from '../test/proxyTestUtils'
import { useProxyIntegration, useVerifyProxyDomain } from './proxyIntegration'

const BASE = '/api/v1/system/proxy-integration'

function Poller() {
  const { data } = useProxyIntegration()
  return <p>{data ? 'loaded' : 'loading'}</p>
}

function Verifier() {
  const verify = useVerifyProxyDomain()
  return (
    <button type="button" onClick={() => verify.mutate('app.example.com')}>
      {verify.data?.domain ?? 'verify'}
    </button>
  )
}

describe('proxy integration queries', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('polls at most MAX_POLLS times after the first load', async () => {
    vi.useFakeTimers()
    // Waiting for a certificate, so polling never stops on its own.
    const data = proxyIntegration({
      domains: [proxyDomain({ certificate: null })],
    })
    const fetchMock = stubFetch({ [`GET ${BASE}`]: () => jsonResponse(data) })
    renderWithProviders(<Poller />)
    for (let i = 0; i < MAX_POLLS + 5; i += 1) {
      await act(() => vi.advanceTimersByTimeAsync(POLL_INTERVAL_MS))
    }
    expect(fetchMock).toHaveBeenCalledTimes(MAX_POLLS + 1)
  })

  it('returns the verified domain row from the integration response', async () => {
    const user = userEvent.setup()
    stubFetch({
      [`POST ${BASE}/verify`]: () =>
        jsonResponse(proxyIntegration({ domains: [proxyDomain()] })),
    })
    renderWithProviders(<Verifier />)
    await user.click(screen.getByRole('button', { name: 'verify' }))
    expect(
      await screen.findByRole('button', { name: 'app.example.com' }),
    ).toBeInTheDocument()
  })
})

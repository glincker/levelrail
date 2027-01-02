import { act } from '@testing-library/react'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { useAutoRecheck } from './useAutoRecheck'
import type { ProxyDomain } from '../queries/proxyIntegration'
import {
  jsonResponse,
  proxyDomain,
  proxyIntegration,
  renderWithProviders,
  stubFetch,
} from '../test/proxyTestUtils'

const VERIFY = '/api/v1/system/proxy-integration/verify'

function Row({ row }: { row: ProxyDomain }) {
  useAutoRecheck(row)
  return null
}

function waitingRow(domain: string) {
  return proxyDomain({
    domain,
    certificate: null,
    recheck_until: new Date(Date.now() + 600_000).toISOString(),
  })
}

function stubVerify() {
  return stubFetch({
    [`POST ${VERIFY}`]: () => jsonResponse(proxyIntegration()),
  })
}

describe('useAutoRecheck', () => {
  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('sends one verify for all waiting domains', async () => {
    const fetchMock = stubVerify()
    renderWithProviders(
      <>
        <Row row={waitingRow('a.example.com')} />
        <Row row={waitingRow('b.example.com')} />
        <Row row={waitingRow('c.example.com')} />
      </>,
    )
    await act(() => vi.advanceTimersByTimeAsync(5_000))
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([VERIFY])
  })

  it('names the domain when only one waits and backs off', async () => {
    const fetchMock = stubVerify()
    renderWithProviders(<Row row={waitingRow('a.example.com')} />)
    await act(() => vi.advanceTimersByTimeAsync(5_000))
    await act(() => vi.advanceTimersByTimeAsync(9_000))
    expect(fetchMock.mock.calls.map(([url]) => url)).toEqual([
      `${VERIFY}?domain=a.example.com`,
    ])
    await act(() => vi.advanceTimersByTimeAsync(1_000))
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('stops once the row unmounts', async () => {
    const fetchMock = stubVerify()
    const view = renderWithProviders(<Row row={waitingRow('a.example.com')} />)
    view.unmount()
    await act(() => vi.advanceTimersByTimeAsync(60_000))
    expect(fetchMock).not.toHaveBeenCalled()
  })
})

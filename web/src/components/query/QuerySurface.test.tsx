import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import { renderInRouter } from '../../test/renderInRouter'
import { QuerySurface } from './QuerySurface'

afterEach(() => vi.unstubAllGlobals())

describe('query surface', () => {
  it('says the DNS source is off and offers to turn it on', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        const dns = url.includes('/dns/queries')
        const body = dns
          ? { enabled: false, privacy: 'full', queries: null }
          : []
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    await renderInRouter(<QuerySurface initialSource="dns" />)
    await waitFor(() =>
      expect(
        screen.getByRole('button', { name: 'Turn on DNS query log' }),
      ).toBeTruthy(),
    )
    expect(screen.getByText('DNS query log is off')).toBeTruthy()
  })

  it('asks for an app on app-bound sources and disables Run', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify([])))),
    )
    await renderInRouter(<QuerySurface initialSource="access" />)
    expect(screen.getByText('Pick an app to search')).toBeTruthy()
    expect(screen.getByRole('button', { name: /Run query/ })).toHaveProperty(
      'disabled',
      true,
    )
  })
})

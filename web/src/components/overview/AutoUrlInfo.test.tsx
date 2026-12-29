import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AutoUrlInfo } from './AutoUrlInfo'

const AUTO = 'https://web.203-0-113-5.sslip.io'
vi.mock('../../queries/appNetwork', () => ({
  useAppNetwork: () => ({ data: { fallback_url: AUTO } }),
}))
vi.mock('../../queries/httpsStatus', () => ({
  httpsStatusQueryOptions: () => ({
    queryKey: ['https'],
    queryFn: () => ({ state: 'issued' }),
  }),
}))

function show(shown: string) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AutoUrlInfo appName="web" shown={shown} />
    </QueryClientProvider>,
  )
}

describe('AutoUrlInfo', () => {
  afterEach(cleanup)

  it('explains the automatic address', () => {
    show(AUTO)
    expect(screen.getByRole('button')).toBeTruthy()
  })

  it('stays away from a custom domain the automatic address sits beside', () => {
    show('https://web.example.com')
    expect(screen.queryByRole('button')).toBeNull()
  })
})

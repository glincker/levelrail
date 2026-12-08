import { afterEach, describe, expect, it, vi } from 'vitest'
import { Route } from './complete'
import { withReturnPath } from '../../lib/connectionState'

const { fetchSession } = vi.hoisted(() => ({ fetchSession: vi.fn() }))
vi.mock('../../queries/security', () => ({ fetchSession }))

async function landing(to?: string): Promise<string | undefined> {
  const beforeLoad = Route.options.beforeLoad as unknown as (args: {
    search: { to?: string }
  }) => Promise<void>
  try {
    await beforeLoad({ search: { to } })
  } catch (thrown) {
    return (thrown as { options: { href?: string } }).options.href
  }
  return undefined
}

afterEach(() => {
  vi.resetAllMocks()
  window.localStorage.clear()
})

describe('/oauth/complete', () => {
  it('lands where the sign-in started', async () => {
    fetchSession.mockResolvedValue({ username: 'ada' })
    expect(await landing('/deploy?repo=x')).toBe('/deploy?repo=x')
  })

  it('ignores a destination on another origin', async () => {
    fetchSession.mockResolvedValue({ username: 'ada' })
    expect(await landing('//other.example')).toBe('/')
    expect(await landing('https://other.example')).toBe('/')
  })

  it('says so when no session came back, keeping the destination', async () => {
    fetchSession.mockRejectedValue(new Error('no session'))
    expect(await landing('/deploy')).toBe(
      '/login?oauth_error=generic&redirect=%2Fdeploy',
    )
  })

  it('adds the destination to a provider start link', () => {
    expect(withReturnPath('/start', '?redirect=%2Fdeploy%3Frepo%3Dx')).toBe(
      '/start?return=%2Fdeploy%3Frepo%3Dx',
    )
    expect(withReturnPath('/start', '?redirect=%2F%2Fother')).toBe('/start')
  })
})

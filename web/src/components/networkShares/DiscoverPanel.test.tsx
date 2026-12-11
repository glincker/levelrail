import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DiscoverPanel } from './DiscoverPanel'
import { Providers } from './testProviders'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

function stubFetch(result: object) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(Response.json(result))),
  )
}

const show = () =>
  render(
    <Providers>
      <DiscoverPanel />
    </Providers>,
  )

describe('DiscoverPanel', () => {
  it('lists what a scan found and warns about an open Docker API', async () => {
    stubFetch({
      subnets: ['192.168.1.0/24'],
      hosts: [{ ip: '192.168.1.9', services: ['smb', 'docker-api'] }],
    })
    show()
    await userEvent.click(screen.getByRole('button', { name: /find nas/i }))
    expect(
      await screen.findByRole('button', { name: /add share/i }),
    ).toBeTruthy()
    expect(screen.getByText(/anyone on this network/i)).toBeTruthy()
  })

  it('explains why it cannot scan and disables the button', async () => {
    stubFetch({
      subnets: [],
      hosts: [],
      limited_reason: 'container_network',
      message: 'cannot see your network',
    })
    show()
    expect(await screen.findByText('cannot see your network')).toBeTruthy()
    expect(screen.getByRole('button', { name: /find nas/i })).toHaveProperty(
      'disabled',
      true,
    )
  })
})

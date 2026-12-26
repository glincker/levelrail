import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { AdoptCandidate } from '../../queries/adoptDiscovery'
import { renderInRouter } from '../../test/renderInRouter'
import { BringRunApply } from './BringRunApply'
import { bringGroups } from './bringModel'

function candidate(name: string): AdoptCandidate {
  return {
    id: `container:${name}`,
    name,
    kind: 'app',
    containers: [],
    would_create: [],
    cannot_carry: [],
    risks: [],
    unknowns: [],
  }
}

describe('BringRunApply', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('records every watched group and reports the one that failed', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
      const body = typeof init?.body === 'string' ? init.body : ''
      return Promise.resolve(
        body.includes('container:api')
          ? new Response(JSON.stringify({ error: 'boom' }), { status: 500 })
          : new Response(JSON.stringify({ plan: { records: [] } })),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    await renderInRouter(
      <BringRunApply
        groups={bringGroups([
          candidate('api'),
          candidate('web'),
          candidate('db'),
        ])}
        picks={{ 'container:db': 'manage' }}
      />,
    )
    await user.click(screen.getByRole('button', { name: 'Record 2 watched' }))
    expect(await screen.findByText('web: recorded.')).toBeInTheDocument()
    expect(screen.getByText(/api: not recorded\. .*boom/)).toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(2)
    expect(screen.getByRole('link', { name: 'Open migration' })).toBeVisible()
  })
})

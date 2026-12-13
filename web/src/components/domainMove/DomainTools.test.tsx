import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import type { Domain } from '../../queries/domains'
import { DomainTools } from './DomainTools'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can: () => true }),
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

const domains = [
  { domain: 'a.example.com', service_name: 'web', kind: 'app' },
] as Domain[]

describe('DomainTools', () => {
  it('checks a move first, then applies it after confirm', async () => {
    const bodies: unknown[] = []
    const fetchMock = vi.fn((_url: string, init?: RequestInit) => {
      const body = JSON.parse(init?.body as string) as { confirm: boolean }
      bodies.push(body)
      return Promise.resolve(
        body.confirm
          ? json({ domain: 'a.example.com', applied: true })
          : json(
              {
                domain: 'a.example.com',
                applied: false,
                requires_confirmation: true,
                message: 'traffic moves from web to api',
              },
              409,
            ),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <DomainTools
        domains={domains}
        apps={[{ name: 'web' }, { name: 'api' }]}
      />,
    )
    const user = userEvent.setup()
    await user.click(screen.getByRole('button', { name: 'Move domain' }))
    await user.selectOptions(screen.getByLabelText('Domain'), 'a.example.com')
    await user.selectOptions(screen.getByLabelText('Move to app'), 'api')
    await user.click(screen.getByRole('button', { name: 'Check' }))
    expect(
      await screen.findByText('traffic moves from web to api'),
    ).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Apply move' }))
    await user.click(
      await screen.findByRole('button', { name: 'Confirm move' }),
    )
    expect(bodies).toEqual([
      { domain: 'a.example.com', from: 'web', to: 'api', confirm: false },
      { domain: 'a.example.com', from: 'web', to: 'api', confirm: true },
    ])
  })
})

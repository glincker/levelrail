import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { ProtectedTagsCard } from './ProtectedTagsCard'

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

describe('ProtectedTagsCard', () => {
  it('lists rules and adds an app scoped rule', async () => {
    const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
      Promise.resolve(
        init?.method === 'POST'
          ? json({ rules: [] }, 201)
          : json({ rules: [{ scope: 'global', pattern: 'latest' }] }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<ProtectedTagsCard />)
    expect(await screen.findByText('latest')).toBeInTheDocument()
    const user = userEvent.setup()
    await user.selectOptions(screen.getByLabelText('Scope'), 'app')
    await user.type(screen.getByLabelText('App name'), 'web')
    await user.type(screen.getByLabelText('Tag glob'), 'release-*')
    await user.click(screen.getByRole('button', { name: 'Protect' }))
    await waitFor(() => {
      const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
      expect(post?.[1]?.body).toBe(
        JSON.stringify({ scope: 'app:web', pattern: 'release-*' }),
      )
    })
  })
})

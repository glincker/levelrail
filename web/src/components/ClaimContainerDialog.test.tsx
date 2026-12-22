import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../i18n'
import { ClaimContainerDialog } from './ClaimContainerDialog'

const navigate = vi.fn()
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => navigate }))

const report = {
  managed_excluded: 0,
  candidates: [
    {
      id: 'container:media',
      name: 'media',
      kind: 'app',
      containers: [{ name: 'media', mounts: [{ target: '/config' }], env: [] }],
    },
  ],
}

describe('ClaimContainerDialog', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('keeps in place by default and gates a copy on the listed losses', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify(report)))),
    )
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ClaimContainerDialog
          containerName="media"
          open
          onOpenChange={vi.fn()}
        />
      </QueryClientProvider>,
    )
    expect(
      await screen.findByRole('button', { name: 'Keep as it is' }),
    ).toBeEnabled()
    await user.click(screen.getByRole('radio', { name: /new app as a copy/ }))
    expect(
      await screen.findByText(/Mounted data: \/config/),
    ).toBeInTheDocument()
    const create = screen.getByRole('button', { name: 'Create copy' })
    expect(create).toBeDisabled()
    await user.click(screen.getByRole('checkbox'))
    expect(create).toBeEnabled()
  })

  it('claims the whole stack by its ID and opens the external app', async () => {
    const calls: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method === 'POST') calls.push(init.body as string)
        const body = init?.method
          ? { plan: { records: [{ name: 'homelab' }] } }
          : report
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ClaimContainerDialog
          containerName="media"
          open
          onOpenChange={vi.fn()}
        />
      </QueryClientProvider>,
    )
    await user.click(screen.getByRole('radio', { name: /new app as a copy/ }))
    await screen.findByText(/Mounted data/)
    await user.click(screen.getByRole('radio', { name: /Keep it as it is/ }))
    await user.click(screen.getByRole('button', { name: 'Keep as it is' }))
    await vi.waitFor(() => {
      expect(navigate).toHaveBeenCalledWith({
        to: '/external-apps/$name',
        params: { name: 'homelab' },
      })
    })
    expect(calls).toEqual(['{"apply":true,"name":"container:media"}'])
  })
})

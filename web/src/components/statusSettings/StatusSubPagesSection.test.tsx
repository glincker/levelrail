import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { StatusSubPagesSection } from './StatusSubPagesSection'
import '@/test/allI18n'

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))

const page = (id: string, title: string, componentIds: string[]) => ({
  id,
  slug: id,
  enabled: false,
  title,
  public_path: `/public/status/p/${id}`,
  component_ids: componentIds,
})

function at(elements: HTMLElement[], index: number): HTMLElement {
  const element = elements[index]
  if (!element) throw new Error(`no element at ${index}`)
  return element
}

function mount() {
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    if (init?.method) return Promise.resolve(Response.json({}))
    return Promise.resolve(
      Response.json(
        url.endsWith('/components')
          ? [
              { id: 'c1', display_name: 'API' },
              { id: 'c2', display_name: 'Web' },
            ]
          : [page('a', 'Alpha', ['c1']), page('b', 'Beta', [])],
      ),
    )
  })
  vi.stubGlobal('fetch', fetchMock)
  render(
    <QueryClientProvider client={new QueryClient()}>
      <StatusSubPagesSection />
    </QueryClientProvider>,
  )
  return fetchMock
}

describe('StatusSubPagesSection', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('says why the component list is missing', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          url.endsWith('/components')
            ? Response.json({ error: 'no components' }, { status: 500 })
            : Response.json([]),
        ),
      ),
    )
    render(
      <QueryClientProvider
        client={
          new QueryClient({ defaultOptions: { queries: { retry: false } } })
        }
      >
        <StatusSubPagesSection />
      </QueryClientProvider>,
    )
    expect(await screen.findByRole('alert')).toHaveTextContent('no components')
  })

  it('moves a free component and locks one owned by another page', async () => {
    const fetchMock = mount()
    const apiOnBeta = at(
      await screen.findAllByRole('checkbox', { name: /API/ }),
      1,
    )
    expect(apiOnBeta).toHaveAttribute('aria-disabled', 'true')
    const webOnBeta = at(screen.getAllByRole('checkbox', { name: /Web/ }), 1)
    await userEvent.click(webOnBeta)
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining('/pages/b/components'),
      expect.objectContaining({ body: '{"component_ids":["c2"]}' }),
    )
  })

  it('asks before moving a component back to the main page', async () => {
    const fetchMock = mount()
    const apiOnAlpha = at(
      await screen.findAllByRole('checkbox', { name: /API/ }),
      0,
    )
    await userEvent.click(apiOnAlpha)
    const confirm = await screen.findByRole('button', {
      name: 'Move to main page',
    })
    expect(
      screen.getByText(/past incidents become visible/),
    ).toBeInTheDocument()
    expect(fetchMock).not.toHaveBeenCalledWith(
      expect.stringContaining('/pages/a/components'),
      expect.anything(),
    )
    await userEvent.click(confirm)
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining('/pages/a/components'),
      expect.objectContaining({ body: '{"component_ids":[]}' }),
    )
  })

  it('will not delete a page that still has components', async () => {
    mount()
    await userEvent.click(
      await screen.findByRole('button', { name: 'Delete Alpha' }),
    )
    expect(
      await screen.findByRole('button', { name: 'Delete status page' }),
    ).toBeDisabled()
    expect(screen.getByText(/Untick its components/)).toBeInTheDocument()
  })

  it('sends only the password when one is set on a page', async () => {
    const fetchMock = mount()
    const first = at(await screen.findAllByLabelText('Page password'), 0)
    await userEvent.type(first, 'hunter2hunter2')
    const set = at(screen.getAllByRole('button', { name: 'Set password' }), 0)
    await userEvent.click(set)
    expect(fetchMock).toHaveBeenCalledWith(
      expect.stringContaining('/pages/a'),
      expect.objectContaining({ body: '{"password":"hunter2hunter2"}' }),
    )
  })
})

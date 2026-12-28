import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { DomainUptimeCard } from './DomainUptimeCard'

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))
vi.mock('../monitors/ProtectedMonitorFix', () => ({
  ProtectedMonitorFix: () => <p>protected fix</p>,
}))
vi.mock('../monitors/MonitorAlertNotice', () => ({
  MonitorAlertNotice: () => null,
}))

function stub(list: Response) {
  const fetchMock = vi.fn((_url: string, init?: RequestInit) =>
    Promise.resolve(
      init?.method === 'POST'
        ? Response.json({ id: 'm1' }, { status: 201 })
        : list.clone(),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('DomainUptimeCard', () => {
  it('creates an https monitor for the domain', async () => {
    const fetchMock = stub(Response.json([]))
    renderWithQueryI18n(<DomainUptimeCard domain="a.example.com" />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Watch from outside' }),
    )
    await waitFor(() => {
      const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
      expect(JSON.parse(post?.[1]?.body as string)).toMatchObject({
        kind: 'http',
        url: 'https://a.example.com',
      })
    })
  })

  it('shows the state of an existing monitor', async () => {
    stub(
      Response.json([
        {
          id: 'm1',
          name: 'Site',
          kind: 'http',
          enabled: true,
          url: 'https://a.example.com/health',
          state: 'down',
        },
      ]),
    )
    renderWithQueryI18n(<DomainUptimeCard domain="a.example.com" />)
    expect(await screen.findByText('Down')).toBeInTheDocument()
    expect(screen.queryByRole('button')).toBeNull()
    expect(screen.getByText('protected fix')).toBeInTheDocument()
  })

  it('stays hidden when monitors are off', async () => {
    const fetchMock = stub(new Response('{}', { status: 404 }))
    const { container } = renderWithQueryI18n(
      <DomainUptimeCard domain="a.example.com" />,
    )
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(container).toBeEmptyDOMElement()
  })
})

import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { ProjectCardChanges } from './ProjectCardChanges'

const at = (hoursAgo: number) =>
  new Date(Date.now() - hoursAgo * 3_600_000).toISOString()

vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (k: string, o?: { count?: number }) =>
    o?.count !== undefined ? `${k}:${o.count}` : k,
}))
const fetchSpy = vi.hoisted(() => vi.fn())
vi.mock('../../queries/appChanges', () => ({
  appChangesKeys: { one: (a: string) => ['c', a] },
  fetchAppChanges: (...args: unknown[]) => {
    fetchSpy(...args)
    return Promise.resolve({
      changes: [
        { at: at(1), kind: 'deploy', actor: 'x', title: 'a' },
        { at: at(2), kind: 'rollback', actor: 'x', title: 'b' },
        { at: at(3), kind: 'env', actor: 'x', title: 'c' },
        { at: at(48), kind: 'deploy', actor: 'x', title: 'old' },
      ],
    })
  },
}))

function wrap(enabled: boolean) {
  const qc = new QueryClient()
  return render(
    <QueryClientProvider client={qc}>
      <ProjectCardChanges apps={['web']} enabled={enabled} />
    </QueryClientProvider>,
  )
}

describe('ProjectCardChanges', () => {
  it('counts deploys and config changes inside 24h only', async () => {
    wrap(true)
    expect(await screen.findByText('wall.changes.deploys:2')).toBeTruthy()
    expect(screen.getByText('wall.changes.configs:1')).toBeTruthy()
  })

  it('asks for the 24h window the strip draws', async () => {
    wrap(true)
    await screen.findByText('wall.changes.deploys:2')
    expect(fetchSpy).toHaveBeenCalledWith('web', '', '24h')
  })

  it('renders nothing before the card is visible', () => {
    const { container } = wrap(false)
    expect(container.firstChild).toBeNull()
  })
})

import { QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render as baseRender, screen } from '@testing-library/react'
import type { ReactElement, ReactNode } from 'react'
import { createTestQueryClient } from '@/test/testQueryClient'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import nodesEn from '../../locales/en/nodes.json'
import type { NodeResource } from '../../types/nodeDetail'
import { NodeListView } from './NodesListPage'
import { parseNodeFilterSearch } from './nodeListFilter'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodes'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn } },
  interpolation: { escapeValue: false },
})

const wizardProps = vi.hoisted(() => ({
  open: undefined as boolean | undefined,
}))
vi.mock('../AddNodeWizard', () => ({
  AddNodeWizard: (props: { open?: boolean }) => {
    wizardProps.open = props.open
    return null
  },
}))
vi.mock('../HelpLink', () => ({ HelpLink: () => null }))
vi.mock('@tanstack/react-router', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@tanstack/react-router')>()),
  Link: ({ to, children }: { to: string; children?: React.ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))
const auth = vi.hoisted(() => ({ root: false }))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => auth.root }))
vi.mock('../builders/BuildersSection', () => ({ BuildersSection: () => null }))
vi.mock('./PendingJoinTokensCard', () => ({
  PendingJoinTokensCard: () => null,
}))
vi.mock('../BuildStrainSuggestion', () => ({
  BuildStrainSuggestion: () => null,
}))
vi.mock('./ZoneSpreadCard', () => ({ ZoneSpreadCard: () => null }))
vi.mock('./ResilienceCard', () => ({ ResilienceCard: () => null }))
vi.mock('./NodePoolsCard', () => ({ NodePoolsCard: () => null }))
vi.mock('./ServerLifecycle', () => ({ UnsettledServersCard: () => null }))
vi.mock('./NodeVersionSkewCard', () => ({ NodeVersionSkewCard: () => null }))
vi.mock('./NodeCertificatesCard', () => ({ NodeCertificatesCard: () => null }))
vi.mock('../NodesTable', () => ({
  NodesTable: () => <div data-testid="nodes-table" />,
}))

function node(over: Partial<NodeResource>): NodeResource {
  return { id: 'nd_1', name: 'web-1', ...over } as NodeResource
}

const none = new Map()

function render(ui: ReactElement) {
  const client = createTestQueryClient()
  return baseRender(ui, {
    wrapper: ({ children }: { children: ReactNode }) => (
      <QueryClientProvider client={client}>{children}</QueryClientProvider>
    ),
  })
}

describe('NodeListView', () => {
  it('shows the slim header, the server table and the connect companion for a lone local server', () => {
    render(
      <NodeListView
        nodes={[node({ is_local: true })]}
        total={1}
        usageByNodeId={none}
        counts={none}
      />,
    )
    expect(screen.getByTestId('page-banner-compact')).toBeTruthy()
    expect(screen.getByTestId('nodes-table')).toBeTruthy()
    expect(screen.getAllByText('Connect more servers').length).toBeGreaterThan(
      0,
    )
    expect(wizardProps.open).toBe(false)
    fireEvent.click(screen.getAllByRole('button', { name: 'Add server' })[0]!)
    expect(wizardProps.open).toBe(true)
  })

  it('shows the full connect scene only when there is no server at all', () => {
    render(
      <NodeListView nodes={[]} total={0} usageByNodeId={none} counts={none} />,
    )
    expect(
      screen.getByRole('group', {
        name: 'Orbit of server types you can connect',
      }),
    ).toBeTruthy()
    expect(screen.queryByTestId('nodes-table')).toBeNull()
  })

  it('switches to the compact banner once a remote node exists', () => {
    render(
      <NodeListView
        nodes={[
          node({ is_local: true }),
          node({ id: 'nd_2', is_local: false }),
        ]}
        total={2}
        usageByNodeId={none}
        counts={none}
      />,
    )
    expect(screen.getByTestId('page-banner-compact')).toBeTruthy()
    expect(screen.getByTestId('nodes-table')).toBeTruthy()
    expect(screen.queryByText('Connect more servers')).toBeNull()
  })

  it('offers the multi server update to root only', () => {
    const view = () => (
      <NodeListView
        nodes={[node({ is_local: true }), node({ id: 'nd_2' })]}
        total={2}
        usageByNodeId={none}
        counts={none}
      />
    )
    const name = 'batch.open'
    const { rerender } = render(view())
    expect(screen.queryByRole('button', { name })).toBeNull()
    auth.root = true
    rerender(view())
    expect(screen.getByRole('button', { name })).toBeTruthy()
    auth.root = false
  })

  it('says a filter emptied the list and clears it', () => {
    const onFilterChange = vi.fn()
    render(
      <NodeListView
        nodes={[node({ is_local: true }), node({ id: 'nd_2', name: 'web-2' })]}
        total={2}
        usageByNodeId={none}
        counts={none}
        filter={{ query: 'nothing', state: null }}
        onFilterChange={onFilterChange}
      />,
    )
    expect(screen.queryByTestId('nodes-table')).toBeNull()
    fireEvent.click(
      screen.getByRole('button', { name: 'filterChips.clearAll' }),
    )
    expect(onFilterChange).toHaveBeenCalledWith({ query: '', state: null })
  })
})

describe('parseNodeFilterSearch', () => {
  it('keeps a known state and drops junk', () => {
    expect(parseNodeFilterSearch({ q: 'web', state: 'offline' })).toEqual({
      q: 'web',
      state: 'offline',
    })
    expect(parseNodeFilterSearch({ q: '', state: 'broken' })).toEqual({})
  })
})

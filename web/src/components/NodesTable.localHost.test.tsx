import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import nodesEn from '../locales/en/nodes.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { NodeResource } from '../types/nodeDetail'
import { NodesTable } from './NodesTable'

void i18next.use(initReactI18next).init({
  lng: 'en',
  ns: ['nodes'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({
    children,
    params,
  }: {
    children?: ReactNode
    params?: { id: string }
  }) => <a href={`/nodes/${params?.id ?? ''}`}>{children}</a>,
}))
vi.mock('./nodes/NodeDiskAlertBar', () => ({
  default: () => null,
  NodeDiskAlertBar: () => null,
}))

describe('NodesTable built-in host row', () => {
  it('links to its own page and says it is built in', () => {
    const host = {
      id: 'local',
      name: 'box',
      status: 'online',
      schedulable: true,
      is_local: true,
      synthetic: true,
    } as NodeResource
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <NodesTable
          nodes={[host]}
          usageByNodeId={new Map()}
          counts={new Map([['local', 3]])}
        />
      </QueryClientProvider>,
    )
    expect(screen.getAllByRole('link', { name: 'box' })[0]).toHaveAttribute(
      'href',
      '/nodes/local',
    )
    expect(screen.getAllByText('Built in').length).toBeGreaterThan(0)
    expect(screen.getAllByText('This machine').length).toBeGreaterThan(0)
    expect(screen.getAllByText('3 resources').length).toBeGreaterThan(0)
    expect(screen.queryByText(/Steal/)).toBeNull()
  })
})

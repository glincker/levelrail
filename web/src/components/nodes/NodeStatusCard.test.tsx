import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import nodesEn from '../../locales/en/nodes.json'
import type { NodeResource } from '../../types/nodeDetail'
import { NodeStatusCard } from './NodeStatusCard'

void i18next.use(initReactI18next).init({
  lng: 'en',
  ns: ['nodes'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', () => ({
  useRouter: () => ({ invalidate: vi.fn() }),
}))
vi.mock('@/hooks/useBrand', () => ({
  useBrand: () => ({ ShortName: 'Testbrand' }),
}))
vi.mock('../ReenrollNodeDialog', () => ({ ReenrollNodeDialog: () => null }))

function renderCard(patch: Partial<NodeResource>) {
  render(<NodeStatusCard node={{ id: 'n1', ...patch } as NodeResource} />)
}

describe('NodeStatusCard', () => {
  it('gives an offline server a next step and the log command', () => {
    renderCard({ status: 'offline' })
    expect(document.body.textContent).toMatch(/testbrand-agent -n 50/)
  })

  it.each([
    { status: 'online' as const },
    {
      status: 'offline' as const,
      status_reason: 'enrolled_never_connected' as const,
    },
  ])('shows no log command for %o', (patch) => {
    renderCard(patch)
    expect(screen.queryByText(/testbrand-agent/)).not.toBeInTheDocument()
  })
})

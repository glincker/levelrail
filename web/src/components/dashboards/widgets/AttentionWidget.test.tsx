import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AttentionWidget } from './AttentionWidget'
import { renderWidget } from './testKit'

vi.mock('@tanstack/react-router', async () =>
  (await import('./testKit')).routerMock(),
)
const state = vi.hoisted(() => ({
  r: {} as {
    items: unknown[]
    isLoading: boolean
    incomplete?: boolean
    refresh?: () => void
  },
}))
vi.mock('@/queries/attention', () => ({ useAttentionItems: () => state.r }))
vi.mock('@/components/status/actions/ItemFixAction', () => ({
  ItemFixAction: ({ item }: { item: { kind?: string; title: string } }) =>
    item.kind ? <button type="button">Fix {item.title}</button> : null,
}))

const item = (n: number) => ({
  id: `i${n}`,
  severity: 'critical',
  title: `Issue ${n}`,
  detail: '',
  target: { kind: 'system' },
})

describe('AttentionWidget', () => {
  it('shows all clear when empty', () => {
    state.r = { items: [], isLoading: false }
    renderWidget(<AttentionWidget />)
    expect(
      screen.getByText('All clear. Nothing needs attention.'),
    ).toBeInTheDocument()
  })

  it('gives no all clear when a source failed', () => {
    state.r = { items: [], isLoading: false, incomplete: true }
    renderWidget(<AttentionWidget />)
    expect(screen.getByRole('alert')).toBeInTheDocument()
    expect(screen.queryByText('All clear. Nothing needs attention.')).toBeNull()
  })

  it('puts a raw error chain in plain words', () => {
    state.r = {
      items: [{ ...item(1), detail: 'deploy: run: connection refused' }],
      isLoading: false,
    }
    renderWidget(<AttentionWidget />)
    expect(screen.getByText('Could not connect to it.')).toBeInTheDocument()
  })

  it('puts the fix button beside the row link, only for a fixable kind', async () => {
    state.r = {
      items: [{ ...item(1), kind: 'backup_failed' }, item(2)],
      isLoading: false,
    }
    renderWidget(<AttentionWidget />)
    const fix = await screen.findByRole('button', { name: 'Fix Issue 1' })
    expect(fix.closest('a')).toBeNull()
    expect(screen.queryByRole('button', { name: 'Fix Issue 2' })).toBeNull()
  })

  it('caps at four items and links to Status', () => {
    state.r = { items: [1, 2, 3, 4, 5, 6].map(item), isLoading: false }
    renderWidget(<AttentionWidget />)
    expect(screen.getByText('Issue 4')).toBeInTheDocument()
    expect(screen.queryByText('Issue 5')).toBeNull()
    expect(
      screen.getByRole('link', { name: /more on Status/ }),
    ).toHaveAttribute('href', '/status')
    expect(screen.getByRole('link', { name: /Issue 1/ })).toHaveAttribute(
      'href',
      '/settings/system-status',
    )
    expect(screen.getByText('2 more on Status')).toBeInTheDocument()
  })
})

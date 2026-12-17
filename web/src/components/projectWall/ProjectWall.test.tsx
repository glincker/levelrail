import type { ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ProjectWall from './ProjectWall'

const state = vi.hoisted(() => ({
  list: [] as { id: string; name: string; created_at: string }[],
  seen: new Set<string>(),
}))

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    params,
  }: {
    children?: ReactNode
    params?: { id: string }
  }) => <a href={`/projects/${params?.id}`}>{children}</a>,
}))
vi.mock('../../queries/projects', () => ({
  useProjects: () => ({ data: state.list }),
}))
vi.mock('../../queries/databases', () => ({
  useDatabases: () => ({ data: [] }),
}))
vi.mock('../CreateProjectDialog', () => ({
  CreateProjectDialog: () => <button type="button">New</button>,
}))
vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (k: string) => k,
}))
vi.mock('./wallTopology', () => ({
  summarize: () => ({ online: 0, total: 0, databases: [] }),
  useWallTopology: (id: string, enabled: boolean) => {
    if (enabled) state.seen.add(id)
    return { data: undefined, isLoading: enabled, isError: false }
  },
}))
vi.mock('./useInViewOnce', () => ({
  useInViewOnce: () => ({ ref: { current: null }, seen: false }),
}))

const row = (id: string) => ({
  id,
  name: id,
  created_at: '2026-01-01T00:00:00Z',
})

describe('ProjectWall', () => {
  beforeEach(() => {
    state.seen.clear()
    localStorage.clear()
    state.list = [row('alpha'), row('beta')]
  })

  it('shows the empty state with a create action', () => {
    state.list = []
    render(<ProjectWall />)
    expect(screen.getByText('wall.empty.title')).toBeTruthy()
    expect(screen.getByText('New')).toBeTruthy()
  })

  it('renders cards, filters by search and toggles the list layout', () => {
    render(<ProjectWall />)
    expect(screen.getAllByRole('link')).toHaveLength(2)
    fireEvent.change(screen.getByLabelText('wall.search'), {
      target: { value: 'alp' },
    })
    expect(screen.getAllByRole('link')).toHaveLength(1)
    fireEvent.change(screen.getByLabelText('wall.search'), {
      target: { value: 'zzz' },
    })
    expect(screen.getByText('wall.noMatch.title')).toBeTruthy()
    fireEvent.click(screen.getByText('wall.noMatch.clear'))
    const toggle = screen.getByText('wall.layoutList')
    fireEvent.click(toggle)
    expect(
      screen.getByText('wall.layoutGrid').getAttribute('aria-pressed'),
    ).toBe('true')
  })

  it('does not fetch topology for cards that are not visible', () => {
    render(<ProjectWall />)
    expect(state.seen.size).toBe(0)
  })
})

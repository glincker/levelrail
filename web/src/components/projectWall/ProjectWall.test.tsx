import { useState, type ReactNode } from 'react'
import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import ProjectWall from './ProjectWall'

const state = vi.hoisted(() => ({
  list: [] as {
    id: string
    name: string
    created_at: string
    summary?: {
      environments?: string[]
      last_deploy_at?: string
      stack?: string[]
    }
  }[],
  seen: new Set<string>(),
  next: 0,
  visibleIdx: new Set<number>(),
}))

vi.mock('@tanstack/react-router', () => ({
  useSearch: () => undefined,
  useNavigate: () => vi.fn(),
  Link: ({ children, to }: { children?: ReactNode; to?: string }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('./boardData', async (importOriginal) => ({
  ...(await importOriginal<typeof import('./boardData')>()),
  useBoardData: () => ({
    apps: [],
    databases: [],
    deploys: [],
    projectByApp: new Map(),
    now: 0,
    since: 0,
    today: 0,
    todayIsFloor: false,
    ready: false,
    deploysReady: false,
    nodes: [],
    costs: undefined,
  }),
}))
vi.mock('../../hooks/useViewMode', () => ({
  useShellMode: () => ({ mode: 'canvas' }),
}))
vi.mock('../../hooks/useAuthUsername', () => ({
  useAuthUsername: () => 'dana',
}))
vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => false }),
}))
vi.mock('../../hooks/useListKeyboard', () => ({
  useListKeyboard: () => ({
    setContainer: () => {},
    hintOpen: false,
    closeHint: () => {},
  }),
}))
vi.mock('../../queries/projects', () => ({
  useProjects: () => ({ data: state.list }),
  useRenameProject: () => ({}),
}))
vi.mock('../CreateProjectDialog', () => ({
  CreateProjectDialog: () => <button type="button">New</button>,
}))
vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (k: string) => k,
}))
vi.mock('../projectGroups/ProjectGroupsDialog', () => ({
  ProjectGroupsDialog: () => null,
}))
vi.mock('../../queries/projectGroups', () => ({
  useProjectGroups: () => ({ data: [] }),
  useProjectsGroups: () => ({}),
}))
vi.mock('./wallTopology', () => ({
  summarize: () => ({ online: 0, total: 0, databases: [] }),
  useWallTopology: (id: string, enabled: boolean) => {
    if (enabled) state.seen.add(id)
    return { data: undefined, isLoading: enabled, isError: false }
  },
}))
vi.mock('./useInViewOnce', () => ({
  useInViewOnce: () => {
    // Each card instance gets a stable index in render order.
    const [index] = useState(() => state.next++)
    return { ref: { current: null }, seen: state.visibleIdx.has(index) }
  },
}))

const row = (id: string) => ({
  id,
  name: id,
  created_at: '2026-01-01T00:00:00Z',
})

describe('ProjectWall', () => {
  beforeEach(() => {
    state.seen.clear()
    state.next = 0
    state.visibleIdx.clear()
    localStorage.clear()
    state.list = [row('alpha'), row('beta')]
  })

  it('shows the empty state with a create action', () => {
    state.list = []
    render(<ProjectWall />)
    expect(screen.getByText('wall.empty.title')).toBeTruthy()
    expect(screen.getByText('wall.empty.templates')).toBeTruthy()
    expect(screen.getAllByText('New').length).toBeGreaterThan(0)
  })

  it('renders cards, filters by search and toggles the list layout', () => {
    render(<ProjectWall />)
    const cards = () => screen.queryAllByRole('listitem')
    expect(cards()).toHaveLength(2)
    fireEvent.change(screen.getByLabelText('wall.search'), {
      target: { value: 'alp' },
    })
    expect(cards()).toHaveLength(1)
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

  it('fetches topology only for cards marked in view', () => {
    state.list = [row('alpha'), row('beta'), row('gamma')]
    state.visibleIdx.add(1)
    render(<ProjectWall />)
    expect(state.seen.has('beta')).toBe(true)
    expect(state.seen.size).toBe(1)
  })

  it('remembers hidden sections per user', () => {
    const { unmount } = render(<ProjectWall />)
    expect(screen.getByText('board.tile.text')).toBeTruthy()
    fireEvent.click(screen.getByText('board.view.label'))
    fireEvent.click(
      screen.getByRole('menuitemcheckbox', { name: 'board.view.newTile' }),
    )
    unmount()
    render(<ProjectWall />)
    expect(screen.queryByText('board.tile.text')).toBeNull()
  })

  it('shows environments, last deploy and known stack logos only', () => {
    state.list = [
      {
        ...row('alpha'),
        summary: {
          environments: ['prod', 'staging'],
          last_deploy_at: '2026-01-02T00:00:00Z',
          stack: ['postgres', 'unknown-kind'],
        },
      },
      row('beta'),
    ]
    render(<ProjectWall />)
    expect(screen.getByText('prod, staging')).toBeTruthy()
    expect(screen.getByText('wall.lastDeploy')).toBeTruthy()
    expect(screen.getByText('wall.noDeploys')).toBeTruthy()
    expect(screen.queryByRole('img', { name: /unknown/i })).toBeNull()
  })
})

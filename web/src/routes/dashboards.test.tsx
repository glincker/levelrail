import { render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'

const state = vi.hoisted(() => ({
  mode: 'classic',
  search: {},
}))

vi.mock('@/hooks/useViewMode', () => ({
  useShellMode: () => ({ mode: state.mode }),
}))
vi.mock('@/components/dashboard/CanvasDashboards', () => ({
  CanvasDashboards: ({ board }: { board?: string }) => (
    <p>canvas board {board ?? 'none'}</p>
  ),
}))
vi.mock('@tanstack/react-router', () => ({
  createFileRoute: () => (options: Record<string, unknown>) => ({
    options,
    useSearch: () => state.search,
  }),
  Navigate: ({ to, search }: { to: string; search: unknown }) => (
    <p>
      redirect {to} {JSON.stringify(search)}
    </p>
  ),
}))

import { Route } from './dashboards'

function page() {
  const Page = Route.options.component as () => React.JSX.Element
  render(<Page />)
}

describe('/dashboards', () => {
  beforeEach(() => {
    state.mode = 'classic'
    state.search = {}
  })

  it('sends Classic to the home Dashboard and keeps ?id= and ?board=', () => {
    state.search = { id: 'abc' }
    page()
    expect(screen.getByText('redirect / {"board":"abc"}')).toBeTruthy()
  })

  it('shows the board page in Canvas instead of redirecting', () => {
    state.mode = 'canvas'
    state.search = { board: 'xyz' }
    page()
    expect(screen.getByText('canvas board xyz')).toBeTruthy()
  })
})

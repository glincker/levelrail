import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { ProjectGroupFolders } from './ProjectGroupFolders'
import { ProjectGroupFilter } from './ProjectGroupFilter'

const state = vi.hoisted(() => ({
  groups: [] as {
    id: string
    name: string
    position: number
    members: { kind: 'app' | 'database'; name: string }[]
  }[],
}))

vi.mock('../../i18n/untypedNamespaceT', () => ({
  useUntypedNamespaceT: () => (k: string, o?: { count?: number }) =>
    o?.count === undefined ? k : `${k}:${o.count}`,
}))
vi.mock('../../queries/projectGroups', () => ({
  useProjectGroups: () => ({ data: state.groups }),
}))

describe('project groups', () => {
  beforeEach(() => {
    state.groups = [
      {
        id: 'g1',
        name: 'Payments',
        position: 0,
        members: [{ kind: 'app', name: 'api' }],
      },
      { id: 'g2', name: 'Data', position: 1, members: [] },
    ]
  })

  it('shows folder chips with member counts', () => {
    render(<ProjectGroupFolders groups={state.groups} />)
    expect(screen.getByText('Payments')).toBeTruthy()
    expect(screen.getByText('1')).toBeTruthy()
  })

  it('renders nothing without groups', () => {
    const { container } = render(<ProjectGroupFolders groups={[]} />)
    expect(container.firstChild).toBeNull()
  })

  it('filters by group and hides when the project has none', () => {
    const onChange = vi.fn()
    const { rerender, container } = render(
      <ProjectGroupFilter projectId="p" value="" onChange={onChange} />,
    )
    fireEvent.change(screen.getByLabelText('wall.groups.filter'), {
      target: { value: 'g2' },
    })
    expect(onChange).toHaveBeenCalledWith('g2')
    state.groups = []
    rerender(<ProjectGroupFilter projectId="p" value="" onChange={onChange} />)
    expect(container.firstChild).toBeNull()
  })
})

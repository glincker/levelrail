import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { BoardData } from './boardData'
import { ProjectPlacement } from './ProjectPlacement'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string) => key,
    i18n: { language: 'en' },
  }),
}))

const node = (id: string, provider: string) => ({
  id,
  name: id,
  provider,
  is_local: false,
})
const app = (name: string, node_id: string) => ({
  name,
  node_id,
  project_id: 'p1',
  image: 'nginx',
})

function board(total: number): BoardData {
  return {
    ready: true,
    nodes: [node('a', 'aws'), node('b', 'hetzner')],
    apps: [app('web', 'a'), app('api', 'b')],
    databases: [],
    costs: {
      month: '2026-11',
      currency: 'USD',
      total,
      projects: [{ project_id: 'p1', project: 'p1', total, apps: [] }],
    },
  } as unknown as BoardData
}

describe('ProjectPlacement', () => {
  it('shows a logo per cloud, the server count and a real cost', () => {
    render(<ProjectPlacement projectId="p1" data={board(12)} />)
    expect(screen.getAllByRole('img', { name: 'cloud' })).toHaveLength(2)
    expect(screen.getByText('servers')).toBeTruthy()
    expect(screen.getByText('cost')).toBeTruthy()
  })

  it('shows no cost without a price', () => {
    render(<ProjectPlacement projectId="p1" data={board(0)} />)
    expect(screen.queryByText('cost')).toBeNull()
  })

  it('shows nothing for a project with nothing placed or priced', () => {
    const { container } = render(
      <ProjectPlacement projectId="other" data={board(12)} />,
    )
    expect(container.innerHTML).toBe('')
  })
})

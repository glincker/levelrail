import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQuery } from '../test/renderWithQuery'
import { MoveToEnvironmentDialog } from './MoveToEnvironmentDialog'

vi.mock('../queries/apps', () => ({
  useSetAppEnvironment: () => ({
    mutate: vi.fn(),
    reset: vi.fn(),
    isPending: false,
    isError: false,
  }),
}))
vi.mock('../queries/environments', () => ({
  useEnvironmentListOptional: () => ({ data: [], isError: false }),
}))
vi.mock('../queries/projects', () => ({
  useProjectListOptional: () => ({ data: [] }),
}))

describe('MoveToEnvironmentDialog dead ends', () => {
  it.each([
    [undefined, '/projects'],
    ['p1', '/projects/p1'],
  ])('links out when the project is %s', (projectId, href) => {
    renderWithQuery(
      <MoveToEnvironmentDialog appName="web" projectId={projectId} />,
    )
    fireEvent.click(screen.getByRole('button'))
    expect(screen.getByRole('link')).toHaveAttribute('href', href)
  })
})

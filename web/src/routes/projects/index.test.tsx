import '@/test/allI18n'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { Route } from './index'

vi.mock('../../components/projects/DefaultEnvBackfill', () => ({
  DefaultEnvBackfill: () => null,
}))
vi.mock('../../components/projectWall/ProjectWall', () => ({
  default: () => <h1>board</h1>,
}))

describe('projects page', () => {
  it('renders the project board', async () => {
    const Page = Route.options.component
    if (!Page) throw new Error('projects route has no component')
    render(<Page />)
    expect(await screen.findByRole('heading', { name: 'board' })).toBeTruthy()
  })
})

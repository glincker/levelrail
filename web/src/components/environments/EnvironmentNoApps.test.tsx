import type { ReactNode } from 'react'
import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { EnvironmentNoApps } from './EnvironmentNoApps'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    params,
    to,
  }: {
    children: ReactNode
    params?: { name?: string }
    to: string
  }) => <a href={to.replace('$name', params?.name ?? '')}>{children}</a>,
}))

describe('EnvironmentNoApps', () => {
  it('links each project app to the page that tags it', () => {
    renderWithQueryI18n(
      <EnvironmentNoApps
        projectId="p1"
        environmentName="staging"
        projectApps={['web']}
      />,
    )
    expect(screen.getByRole('link', { name: 'web' })).toHaveAttribute(
      'href',
      '/apps/web/overview',
    )
  })

  it('offers to create something when the project has no apps', () => {
    renderWithQueryI18n(
      <EnvironmentNoApps
        projectId="p1"
        environmentName="staging"
        projectApps={[]}
      />,
    )
    expect(screen.queryByRole('list')).not.toBeInTheDocument()
    expect(screen.getAllByRole('link').length).toBeGreaterThan(0)
  })
})

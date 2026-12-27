import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import type { AppDetail } from '../../types/appDetail'
import { RecommendedSetup } from './RecommendedSetup'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children, ...props }: { to: string; children?: ReactNode }) => (
    <a href={to} {...props}>
      {children}
    </a>
  ),
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('./OverviewSuggestions', () => ({ OverviewSuggestions: () => null }))

const app = { name: 'web', domains: [] } as unknown as AppDetail

function renderSetup() {
  render(
    <RecommendedSetup
      app={app}
      hasGitSource={false}
      imageDeployed={false}
      descriptors={[]}
      dismissSuggestion={vi.fn()}
      onHide={vi.fn()}
    />,
  )
}

describe('RecommendedSetup', () => {
  it('shows the next unfinished step while collapsed', () => {
    renderSetup()
    expect(
      screen.getByRole('link', { name: 'Connect a domain' }),
    ).toHaveAttribute('href', '/apps/$name/domains')
    expect(
      screen.queryByRole('link', { name: 'Add a health check' }),
    ).toBeNull()
  })

  it('reveals the rest behind Show all', async () => {
    renderSetup()
    await userEvent.click(screen.getByRole('button', { name: 'showAll' }))
    expect(
      screen.getByRole('link', { name: 'Add a health check' }),
    ).toBeVisible()
  })
})

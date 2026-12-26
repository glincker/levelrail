import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18n from '../i18n'
import type { DeployAttempt } from '../types/deployAttempt'
import { CacheWarningNote } from './CacheWarningNote'

await i18n.loadNamespaces('appBuildCache')

vi.mock('@tanstack/react-router', () => ({
  Link: ({ to }: { to: string }) => <a href={to}>settings</a>,
}))

const attempt: DeployAttempt = {
  id: 'd1',
  service_name: 'web',
  image: 'web:1',
  status: 'succeeded',
  started_at: '2026-01-01T00:00:00Z',
}

describe('CacheWarningNote', () => {
  it('shows the warning once with a settings link', () => {
    render(
      <CacheWarningNote
        appName="web"
        attempt={{ ...attempt, cache_warning: 'build cache skipped' }}
      />,
    )
    expect(screen.getAllByText(/build cache skipped/)).toHaveLength(1)
    expect(screen.getByRole('link')).toBeTruthy()
  })

  it('renders nothing without a warning', () => {
    const { container } = render(
      <CacheWarningNote appName="web" attempt={attempt} />,
    )
    expect(container.firstChild).toBeNull()
  })
})

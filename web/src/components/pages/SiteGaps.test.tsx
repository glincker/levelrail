import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { SiteDeployFailed } from './SiteDeployFailed'
import { SiteLinkActions } from './SiteLinkActions'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, o?: { reason?: string }) =>
      o?.reason ? `${key} ${o.reason}` : key,
  }),
}))

const deploy = { id: 'd1', source: 'git_push', started_at: '2026-01-01' }

describe('static site gaps', () => {
  it('shows why the last deploy failed', () => {
    render(
      <SiteDeployFailed
        deploy={{ ...deploy, status: 'failed', error: 'exit 1' }}
      />,
    )
    expect(screen.getByText('siteLinks.failedReason exit 1')).toBeTruthy()
  })

  it('stays quiet for a successful deploy', () => {
    const { container } = render(
      <SiteDeployFailed deploy={{ ...deploy, status: 'succeeded' }} />,
    )
    expect(container).toBeEmptyDOMElement()
  })

  it('opens and copies the site URL', () => {
    render(<SiteLinkActions url="https://docs.example.com" site="docs" />)
    expect(screen.getByLabelText('siteLinks.open').getAttribute('href')).toBe(
      'https://docs.example.com',
    )
    expect(screen.getByLabelText('siteLinks.copy')).toBeTruthy()
  })
})

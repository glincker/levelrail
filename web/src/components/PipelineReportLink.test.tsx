import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it } from 'vitest'
import { PipelinesI18n } from '../test/pipelinesI18n'
import { PipelineReportLink } from './PipelineReportLink'

function wrap(node: ReactNode) {
  return render(<PipelinesI18n>{node}</PipelinesI18n>)
}

describe('PipelineReportLink', () => {
  it('shows a dash when nothing was reported', () => {
    wrap(<PipelineReportLink />)
    expect(screen.getByText('-')).toBeTruthy()
  })

  it('links to the commit on the forge with the posted state', () => {
    wrap(
      <PipelineReportLink
        report={{
          provider: 'github',
          state: 'success',
          url: 'https://github.com/o/r/commit/abc',
        }}
      />,
    )
    const link = screen.getByRole('link', {
      name: 'Reported to GitHub (success)',
    })
    expect(link.getAttribute('href')).toBe('https://github.com/o/r/commit/abc')
  })

  it('shows the pending state while the run is still going', () => {
    wrap(
      <PipelineReportLink
        report={{
          provider: 'gitea',
          state: 'pending',
          url: 'https://git.example.com/o/r/commit/abc',
        }}
      />,
    )
    expect(
      screen.getByRole('link', { name: 'Reported to Gitea (pending)' }),
    ).toBeTruthy()
  })

  it('shows the warning when the post failed', () => {
    wrap(
      <PipelineReportLink
        report={{
          provider: 'gitlab',
          warning: 'rate limited by the git provider',
        }}
      />,
    )
    expect(screen.getByText(/Not reported to GitLab/)).toBeTruthy()
    expect(screen.queryByRole('link')).toBeNull()
  })
})

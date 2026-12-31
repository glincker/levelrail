import type { ReactNode } from 'react'
import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { QuietAppsWidget } from './QuietAppsWidget'
import { renderWidget } from './testKit'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="#">{children}</a>,
}))

vi.mock('@/queries/quietApps', () => ({
  useQuietApps: () => ({
    isLoading: false,
    error: null,
    data: {
      days: 30,
      truncated: false,
      apps: [{ name: 'worker', status: 'unknown', reason: 'no_domain' }],
    },
  }),
}))

describe('QuietAppsWidget', () => {
  it('labels an app with unknown traffic as unknown', () => {
    renderWidget(<QuietAppsWidget />)
    expect(screen.getByText('Traffic unknown')).toBeInTheDocument()
  })
})

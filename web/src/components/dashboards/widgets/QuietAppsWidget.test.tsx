import type { ReactNode } from 'react'
import { QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { QuietAppsWidget } from './QuietAppsWidget'
import { renderWidget } from './testKit'
import { createTestQueryClient } from '@/test/testQueryClient'

const { applySleepBulk } = vi.hoisted(() => ({
  applySleepBulk: vi.fn((req: { action: string; apps: string[] }) =>
    Promise.resolve({
      items: req.apps.map((name) => ({ name, status: 'done', reasons: [] })),
    }),
  ),
}))

vi.mock('@/queries/sleepBulk', () => ({ applySleepBulk }))

vi.mock('@/queries/appResourceUsage', () => ({
  useAppResourceUsage: () => ({
    data: [{ name: 'old', memory_usage_bytes: 104857600 }],
  }),
}))

function renderQuiet() {
  renderWidget(
    <QueryClientProvider client={createTestQueryClient()}>
      <QuietAppsWidget />
    </QueryClientProvider>,
  )
}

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
      apps: [
        { name: 'worker', status: 'unknown', reason: 'no_domain' },
        { name: 'old', status: 'quiet' },
      ],
    },
  }),
}))

describe('QuietAppsWidget', () => {
  it('labels an app with unknown traffic as unknown', () => {
    renderQuiet()
    expect(screen.getByText('Traffic unknown')).toBeInTheDocument()
  })

  it('sleeps only selected quiet apps and undoes it', async () => {
    renderQuiet()
    expect(screen.getAllByRole('checkbox')).toHaveLength(1)
    fireEvent.click(screen.getByRole('checkbox', { name: 'Select old' }))
    expect(screen.getByText(/^Frees about/)).toBeInTheDocument()
    fireEvent.click(screen.getByRole('button', { name: 'Sleep 1 app' }))
    fireEvent.click(await screen.findByRole('button', { name: 'Undo' }))
    expect(await screen.findByText('Woke 1 app.')).toBeInTheDocument()
    expect(applySleepBulk).toHaveBeenLastCalledWith({
      action: 'wake',
      apps: ['old'],
    })
  })
})

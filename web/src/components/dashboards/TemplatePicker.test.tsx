import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import '@/i18n'
import { TemplatePicker } from './TemplatePicker'

const state = vi.hoisted(() => ({ failed: false }))

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('@/components/ApiErrorAlert', () => ({ ApiErrorAlert: () => null }))
vi.mock('@/queries/apps', () => ({
  useAppListOptional: () => ({ data: [] }),
}))
vi.mock('@/queries/connectedSources', () => ({
  useConnectedSources: () => new Set(),
  missingSources: () => [],
  missingAnySources: () => [],
}))
vi.mock('@/queries/customDashboards', () => ({
  useDashboardTemplates: () =>
    state.failed
      ? { data: undefined, isError: true, isPending: false, refetch: vi.fn() }
      : {
          data: [
            {
              key: 'custom',
              needs_target: 'app',
              doc: { name: 'Mine', widgets: [] },
            },
          ],
          isError: false,
          isPending: false,
        },
}))

describe('TemplatePicker', () => {
  it('says why an app layout is disabled when there are no apps', async () => {
    state.failed = false
    render(<TemplatePicker busy={false} onPick={vi.fn()} />)
    expect(await screen.findByText('Go to apps')).toBeTruthy()
  })

  it('offers a retry when the layouts fail to load', async () => {
    state.failed = true
    render(<TemplatePicker busy={false} onPick={vi.fn()} />)
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeTruthy()
  })
})

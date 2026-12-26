import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import SiteGitCard from './SiteGitCard'
import { ApiError } from '../../lib/apiError'

const h = vi.hoisted(() => {
  const previews: Record<string, unknown> = { data: [] }
  return { mutate: vi.fn(), refetch: vi.fn(), previews }
})

vi.mock('../overview/useAppUrl', async (importOriginal) => {
  const real = await importOriginal<typeof import('../overview/useAppUrl')>()
  return { ...real, useDomainUrl: () => (d: string) => real.domainUrl(d) }
})
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (k: string) => k }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))
vi.mock('../../queries/gitSources', () => ({
  useGitSource: () => ({
    data: {
      repo_url: 'https://github.com/a/site',
      branch: 'main',
      trigger_mode: 'push',
    },
  }),
}))
vi.mock('../../queries/gitDeploySettings', () => ({
  useSetGitDeploySettings: () => ({ mutate: h.mutate, isPending: false }),
}))
vi.mock('../../queries/gitSourceConnect', () => ({
  useDeployGitSource: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('../../queries/pagesSites', () => ({
  usePagesSiteDetail: () => ({ data: undefined }),
}))
vi.mock('../../queries/previewEnvironments', () => ({
  usePreviewEnvironments: () => h.previews,
}))
vi.mock('@/components/LoadError', () => ({
  LoadError: ({ onRetry }: { onRetry: () => void }) => (
    <button onClick={onRetry}>retry</button>
  ),
}))

beforeEach(() => h.mutate.mockReset())

describe('SiteGitCard previews load failure', () => {
  it('offers a retry, and stays quiet on 501', () => {
    h.previews = { isError: true, error: new Error('boom'), refetch: h.refetch }
    render(<SiteGitCard name="site" />)
    fireEvent.click(screen.getByRole('button', { name: 'retry' }))
    expect(h.refetch).toHaveBeenCalled()
    cleanup()
    h.previews = {
      isError: true,
      error: new ApiError(501, 'no'),
      refetch: h.refetch,
    }
    render(<SiteGitCard name="site" />)
    expect(screen.queryByRole('button', { name: 'retry' })).toBeNull()
    cleanup()
    h.previews = { data: [] }
  })
})

describe('SiteGitCard trigger', () => {
  it('shows the current mode and saves a change at once', () => {
    render(<SiteGitCard name="site" />)
    const group = screen.getByRole('radiogroup', { name: 'git.card.onPush' })
    expect(group.querySelector('input:checked')?.getAttribute('value')).toBe(
      'push',
    )
    fireEvent.click(screen.getByLabelText('git.card.triggerManual'))
    expect(h.mutate.mock.calls[0]?.[0]).toEqual({ trigger_mode: 'manual' })
  })
})

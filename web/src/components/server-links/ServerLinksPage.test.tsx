import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { ServerLinksPage } from './ServerLinksPage'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, search }: { to: string; search?: Record<string, string> }) => (
    <a href={`${to}?${new URLSearchParams(search).toString()}`}>open</a>
  ),
}))
vi.mock('../PageBanner', () => ({ PageBanner: () => null }))
vi.mock('../../queries/projects', () => ({
  useProjectListOptional: () => ({ data: [] }),
}))
vi.mock('./useStepUp', () => ({
  shownError: () => null,
  useStepUp: () => ({ onError: () => () => {}, dialog: null }),
}))
vi.mock('../../queries/serverLinks', () => {
  const idle = () => ({ mutate: () => {}, reset: () => {}, error: null })
  return {
    useServerLinks: () => ({
      data: {
        enabled: false,
        available: false,
        reason: 'linking is turned off',
        links: [],
      },
    }),
    useSuspendServerLink: idle,
    useResumeServerLink: idle,
    useRevokeServerLink: idle,
  }
})

describe('ServerLinksPage turned off', () => {
  it('links straight to the linking switch', () => {
    render(
      <AllI18n>
        <ServerLinksPage />
      </AllI18n>,
    )
    expect(screen.getByRole('link').getAttribute('href')).toBe(
      '/settings/security-runtime?category=security&q=linking.enabled',
    )
  })
})

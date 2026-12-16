import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Wrap } from './onboardingTestKit'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))
vi.mock('../getStarted/FirstAppStatus', () => ({
  FirstAppStatus: () => null,
}))

import { SampleAppDeploy } from './SampleAppDeploy'

afterEach(() => {
  vi.restoreAllMocks()
})

describe('SampleAppDeploy', () => {
  it('preselects the sample app and deploys the nginx template', async () => {
    const fetchMock = vi.fn().mockResolvedValue(
      new Response(JSON.stringify({ app_id: 'nginx', services: [] }), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <Wrap>
        <SampleAppDeploy />
      </Wrap>,
    )
    expect(screen.getByRole('radio', { checked: true })).toHaveTextContent(
      'Deploy a sample app',
    )
    fireEvent.click(screen.getByRole('button', { name: 'Deploy' }))
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalledWith(
        '/api/v1/service-templates/nginx/deploy',
        { method: 'POST' },
      )
    })
  })
})

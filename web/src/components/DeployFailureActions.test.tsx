import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { DeployFailure } from '../types/deployFailure'
import { DeployFailureActions } from './DeployFailureActions'

vi.mock('react-i18next', async (load) => ({
  ...(await load<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))
vi.mock('../hooks/useRedeployApp', () => ({
  useRedeployApp: () => ({ redeploy: vi.fn(), isPending: false }),
}))
vi.mock('../queries/gitSources', () => ({
  useGitSource: () => ({ data: undefined }),
}))
vi.mock('../queries/rebuildApp', () => ({
  useRebuildApp: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('./deployDetail/RegistryLoginFix', () => ({
  RegistryLoginFix: () => <button>login fix</button>,
}))
vi.mock('./deployDetail/FreeDiskFix', () => ({
  FreeDiskFix: ({ buildFailed }: { buildFailed: boolean }) => (
    <button>{buildFailed ? 'free build disk' : 'free disk'}</button>
  ),
}))
vi.mock('./HealthCheckFix', () => ({ HealthCheckFix: () => null }))

function show(code: string, image?: string, failingStep?: string) {
  const failure = {
    code,
    deploy_id: 'dep_1',
    failing_step: failingStep,
  } as DeployFailure
  render(<DeployFailureActions failure={failure} appName="web" image={image} />)
}

describe('DeployFailureActions', () => {
  it('offers a login on a registry rate limit', async () => {
    show('registry_rate_limited', 'nginx')
    expect(
      await screen.findByRole('button', { name: 'login fix' }),
    ).toBeTruthy()
  })

  it('offers to free space on a full disk', async () => {
    show('disk_full', 'nginx', 'building')
    expect(
      await screen.findByRole('button', { name: 'free build disk' }),
    ).toBeTruthy()
  })

  it('offers no space button without an image', () => {
    show('disk_full')
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('links a platform mismatch to the build settings', () => {
    show('platform_mismatch', 'nginx')
    expect(screen.getByRole('link').getAttribute('href')).toBe(
      '/apps/web/source#build-settings',
    )
  })
})

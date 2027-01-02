import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import type { DeployFailure } from '../types/deployFailure'
import { DeployFailureActions } from './DeployFailureActions'

vi.mock('react-i18next', async (load) => ({
  ...(await load<typeof import('react-i18next')>()),
  useTranslation: () => ({
    t: (key: string, options?: { value?: string }) =>
      options?.value ? `${key} ${options.value}` : key,
  }),
}))
const mocks = vi.hoisted(() => ({
  redeploy: vi.fn(),
  update: vi.fn((_app: unknown, options: { onSuccess: () => void }) => {
    options.onSuccess()
  }),
  action: 'raise',
}))
vi.mock('../hooks/useRedeployApp', () => ({
  useRedeployApp: () => ({ redeploy: mocks.redeploy, isPending: false }),
}))
vi.mock('../queries/apps', () => {
  const app = { name: 'web', resources: { cpu_millis: 500 } }
  return {
    appDetailQueryOptions: () => ({
      queryKey: ['app'],
      queryFn: () => app,
      initialData: app,
    }),
    useUpdateApp: () => ({ mutate: mocks.update, isPending: false }),
  }
})
vi.mock('../queries/resourceRecommendation', () => ({
  useResourceRecommendation: () => ({
    data: {
      memory: {
        action: mocks.action,
        current_limit: 268435456,
        suggested_limit: 536870912,
      },
    },
  }),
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
vi.mock('./sandboxEntry/TryInSandbox', () => ({ TryInSandbox: () => null }))

function show(code: string, image?: string, failingStep?: string) {
  const failure = {
    code,
    deploy_id: 'dep_1',
    failing_step: failingStep,
  } as DeployFailure
  render(
    <QueryClientProvider client={new QueryClient()}>
      <DeployFailureActions failure={failure} appName="web" image={image} />
    </QueryClientProvider>,
  )
}

describe('DeployFailureActions', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    mocks.action = 'raise'
  })

  it('raises the memory limit and deploys again', () => {
    show('oom_killed', 'nginx')
    fireEvent.click(
      screen.getByRole('button', { name: /failureActions.raiseMemory 512/ }),
    )
    expect(mocks.update).toHaveBeenCalledWith(
      {
        name: 'web',
        resources: { cpu_millis: 500, memory_bytes: 536870912 },
      },
      expect.anything(),
    )
    expect(mocks.redeploy).toHaveBeenCalledOnce()
  })

  it('offers no raise when the advisor has none', () => {
    mocks.action = 'keep'
    show('oom_killed', 'nginx')
    expect(screen.queryByRole('button')).toBeNull()
  })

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

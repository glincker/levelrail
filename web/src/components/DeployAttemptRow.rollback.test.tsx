import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import deploySafetyEn from '../locales/en/deploySafety.json'
import commonEn from '../locales/en/common.json'
import deploysEn from '../locales/en/deploys.json'
import uiSharedEn from '../locales/en/uiShared.json'
import type { DeployAttempt } from '../types/deployAttempt'
import { DeployAttemptRow } from './DeployAttemptRow'
import { createTestQueryClient } from '@/test/testQueryClient'

// No <RouterProvider> is mounted, so Link and useNavigate are stubbed.
vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => vi.fn(),
    Link: ({
      children,
      to,
      params,
      ...rest
    }: {
      children?: ReactNode
      to?: string
      params?: Record<string, string>
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a
        href={(to ?? '').replace(
          /\$(\w+)/g,
          (_m, key: string) => params?.[key] ?? '',
        )}
        {...rest}
      >
        {children}
      </a>
    ),
  }
})
vi.mock('../queries/rollbackData', () => ({
  useRollbackData: () => ({
    data: { verdict: 'none', databases: [] },
    isPending: false,
  }),
  useRefreshRollbackData: () => ({
    isPending: false,
    isError: false,
    mutate: vi.fn(),
  }),
}))
vi.mock('../queries/deploys', () => ({
  isPendingApproval: () => false,
  useTriggerDeploy: () => ({ isPending: false, mutate: vi.fn() }),
}))
const rollbackMutate = vi.hoisted(() =>
  vi.fn<(vars: unknown, options?: unknown) => Promise<unknown>>(() =>
    Promise.resolve({}),
  ),
)
const compare = vi.hoisted(() => vi.fn())
vi.mock('../queries/deployCompare', () => ({
  useDeployCompareQuery: (...args: unknown[]) => {
    compare(...args)
    return { data: undefined, isPending: false }
  },
}))
vi.mock('../hooks/useRollbackOffer', () => ({ useRollbackOffer: () => null }))
vi.mock('../queries/deployControl', () => ({
  useRollbackToDeploy: () => ({
    isPending: false,
    mutateAsync: rollbackMutate,
  }),
  useCancelDeploy: () => ({ isPending: false, mutate: vi.fn() }),
}))
vi.mock('../queries/gitSources', () => ({
  gitSourceQueryOptions: () => ({
    queryKey: ['git'],
    queryFn: () => null,
  }),
}))
vi.mock('../queries/publishLock', () => ({
  usePublishLockActions: () => ({
    publish: { mutate: vi.fn() },
    rollbackAndLock: { isPending: false, mutate: vi.fn() },
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'deploys', 'uiShared', 'deploySafety'],
  defaultNS: 'common',
  resources: {
    en: {
      common: commonEn,
      deploys: deploysEn,
      uiShared: uiSharedEn,
      deploySafety: deploySafetyEn,
    },
  },
  interpolation: { escapeValue: false },
})

const target: DeployAttempt = {
  id: 'dep_old',
  service_name: 'web',
  image: 'web:1',
  image_digest: 'sha256:abc',
  status: 'succeeded',
  started_at: '2026-09-24T10:00:00Z',
}

function renderRow() {
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <DeployAttemptRow
          appName="web"
          attempt={target}
          isLatestAttempt={false}
          conditions={[]}
          isSelected={false}
          onToggleSelected={vi.fn()}
          protectedEnv={undefined}
          ackProtected={false}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('DeployAttemptRow rollback confirmation', () => {
  beforeEach(() => {
    rollbackMutate.mockClear()
  })

  it('opens a confirm naming the target and waits before rolling back', async () => {
    const user = userEvent.setup()
    renderRow()
    await user.click(screen.getByRole('button', { name: 'Roll back' }))
    expect(await screen.findByText(/Releases after it stay/)).toBeTruthy()
    expect(rollbackMutate).not.toHaveBeenCalled()
    expect(compare).toHaveBeenCalledWith('web', 'dep_old', true)
    const dialog = screen.getByRole('dialog', { name: 'Roll back to web:1?' })
    await user.click(within(dialog).getByRole('button', { name: 'Roll back' }))
    expect(rollbackMutate).toHaveBeenCalledTimes(1)
    expect(rollbackMutate.mock.calls[0]?.[0]).toMatchObject({
      deployId: 'dep_old',
    })
  })

  it('does not roll back when the confirm is cancelled', async () => {
    const user = userEvent.setup()
    renderRow()
    await user.click(screen.getByRole('button', { name: 'Roll back' }))
    await user.keyboard('{Escape}')
    expect(rollbackMutate).not.toHaveBeenCalled()
  })

  it('asks to confirm before the menu item rolls back', async () => {
    const user = userEvent.setup()
    renderRow()
    await user.click(screen.getByRole('button', { name: /actions/i }))
    await user.click(await screen.findByRole('menuitem', { name: /promote/i }))
    const dialog = await screen.findByRole('dialog', {
      name: 'Roll back to web:1?',
    })
    expect(rollbackMutate).not.toHaveBeenCalled()
    await user.click(within(dialog).getByRole('button', { name: 'Roll back' }))
    expect(rollbackMutate).toHaveBeenCalledTimes(1)
  })
})

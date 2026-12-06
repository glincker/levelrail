import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import commonEn from '../locales/en/common.json'
import deploysEn from '../locales/en/deploys.json'
import uiSharedEn from '../locales/en/uiShared.json'
import type { DeployAttempt } from '../types/deployAttempt'
import { DeployAttemptRow } from './DeployAttemptRow'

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
vi.mock('../queries/deploys', () => ({
  isPendingApproval: () => false,
  useTriggerDeploy: () => ({ isPending: false, mutate: vi.fn() }),
}))
vi.mock('../queries/deployControl', () => ({
  useRollbackToDeploy: () => ({ isPending: false, mutate: vi.fn() }),
  useCancelDeploy: () => ({ isPending: false, mutate: vi.fn() }),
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
  ns: ['common', 'deploys', 'uiShared'],
  defaultNS: 'common',
  resources: {
    en: { common: commonEn, deploys: deploysEn, uiShared: uiSharedEn },
  },
  interpolation: { escapeValue: false },
})

const base: DeployAttempt = {
  id: 'dep_second',
  service_name: 'web',
  image: 'web:2',
  status: 'failed',
  started_at: '2026-09-24T10:00:00Z',
}

function renderRow(attempt: DeployAttempt) {
  render(
    <I18nextProvider i18n={i18n}>
      <DeployAttemptRow
        appName="web"
        attempt={attempt}
        isLatestAttempt={false}
        conditions={[]}
        isSelected={false}
        onToggleSelected={vi.fn()}
        protectedEnv={undefined}
        ackProtected={false}
      />
    </I18nextProvider>,
  )
}

describe('DeployAttemptRow automatic retry', () => {
  it('shows the retry number, reason and when it runs', () => {
    renderRow({
      ...base,
      status: 'queued',
      retry: {
        attempt: 1,
        max: 2,
        code: 'registry_rate_limited',
        next_at: new Date(Date.now() + 120_000).toISOString(),
      },
    })
    expect(screen.getByText(/Automatic retry 1 of 2/)).toBeTruthy()
    expect(screen.getByText(/after registry rate limited/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Cancel retry' })).toBeTruthy()
  })

  it('shows no cancel once the retry has started', () => {
    renderRow({
      ...base,
      status: 'failed',
      retry: { attempt: 2, max: 2, code: 'git_host_unreachable' },
    })
    expect(screen.getByText(/Automatic retry 2 of 2/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Cancel retry' })).toBeNull()
  })

  it('shows nothing for an ordinary deploy', () => {
    renderRow(base)
    expect(screen.queryByText(/Automatic retry/)).toBeNull()
  })
})

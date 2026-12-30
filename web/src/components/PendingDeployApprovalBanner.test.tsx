import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import {
  DeployApprovalNotice,
  PendingDeployApprovalBanner,
} from './PendingDeployApprovalBanner'
import type { DeployApprovalResource } from '../types/deployApproval'
import deploysEn from '../locales/en/deploys.json'
import lifecycleEn from '../locales/en/lifecycle.json'
import riskyEn from '../locales/en/riskyApprovals.json'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a>{children}</a>,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['riskyApprovals', 'deploys', 'lifecycle'],
  defaultNS: 'riskyApprovals',
  resources: {
    en: {
      riskyApprovals: riskyEn,
      deploys: deploysEn,
      lifecycle: lifecycleEn,
    },
  },
  interpolation: { escapeValue: false },
})

const rejected = {
  id: 'appr_1',
  service_name: 'web',
  status: 'rejected',
  requested_by_name: 'Sam',
  approved_by_name: 'Dana',
  reason: 'wrong tag',
  created_at: '2026-10-01T10:00:00Z',
  expires_at: '2026-10-02T10:00:00Z',
  decided_at: '2026-10-01T11:00:00Z',
}

function renderBanner(attemptStartedAt?: string) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      let body: unknown = { approvals: [] }
      if (url.includes('deploy-attempts')) {
        body = attemptStartedAt
          ? [{ id: 'a1', status: 'succeeded', started_at: attemptStartedAt }]
          : []
      } else if (url.includes('status=all')) {
        body = { approvals: [rejected] }
      }
      return Promise.resolve(new Response(JSON.stringify(body)))
    }),
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={testI18n}>
        <PendingDeployApprovalBanner appName="web" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
  window.localStorage.clear()
})

describe('PendingDeployApprovalBanner outcome', () => {
  it('says who rejected and why until dismissed', async () => {
    renderBanner()
    expect(
      await screen.findByText('The request from Sam was rejected by Dana.'),
    ).toBeTruthy()
    expect(screen.getByText('Reason: wrong tag')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Dismiss' }))
    expect(screen.queryByText('Reason: wrong tag')).toBeNull()
  })

  it('stays quiet after a newer deploy', async () => {
    renderBanner('2026-10-01T12:00:00Z')
    await vi.waitFor(() => {
      expect(fetch).toHaveBeenCalledWith(
        expect.stringContaining('deploy-attempts'),
        { signal: expect.any(AbortSignal) as AbortSignal },
      )
    })
    await new Promise((resolve) => setTimeout(resolve, 20))
    expect(screen.queryByText('Reason: wrong tag')).toBeNull()
  })
})

describe('DeployApprovalNotice for a delete', () => {
  it('does not talk about a deploy', () => {
    const approval = {
      id: 'appr_2',
      service_name: 'web',
      action: 'delete_app',
      status: 'pending',
      image: '',
      requested_by_name: 'Sam',
      approvals_required: 2,
      approvals_received: 1,
    } as DeployApprovalResource
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={testI18n}>
          <DeployApprovalNotice approval={approval} />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    expect(screen.getByText(/before the app is deleted/)).toBeTruthy()
    expect(screen.getByText(/The action runs/)).toBeTruthy()
    expect(screen.queryByText(/before it deploys|The deploy runs/)).toBeNull()
  })
})

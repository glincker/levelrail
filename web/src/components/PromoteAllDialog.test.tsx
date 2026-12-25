import type { ReactNode } from 'react'
import { fireEvent, render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import deploysEn from '../locales/en/deploys.json'
import smartDeployEn from '../locales/en/smartDeploy.json'
import { PromoteAllDialog, PromoteAllRow } from './PromoteAllDialog'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      params,
    }: {
      children: ReactNode
      params?: { name: string }
    }) => <a href={`/apps/${params?.name ?? ''}/deploys`}>{children}</a>,
  }
})

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['deploys', 'smartDeploy'],
  defaultNS: 'deploys',
  resources: { en: { deploys: deploysEn, smartDeploy: smartDeployEn } },
  interpolation: { escapeValue: false },
})

const plan = {
  source_app: 'web',
  target_app: 'web-prod',
  from_image: 'a:1',
  to_image: 'a:2',
  status: 'ready',
}

describe('PromoteAllRow', () => {
  it('shows env contract warning keys only when present', () => {
    const { rerender } = render(
      <I18nextProvider i18n={testI18n}>
        <ul>
          <PromoteAllRow plan={plan} />
        </ul>
      </I18nextProvider>,
    )
    expect(screen.queryByText(/contract warning/i)).toBeNull()
    rerender(
      <I18nextProvider i18n={testI18n}>
        <ul>
          <PromoteAllRow plan={{ ...plan, warnings: ['KEY_A', 'KEY_B'] }} />
        </ul>
      </I18nextProvider>,
    )
    expect(screen.getByText(/KEY_A, KEY_B/)).toBeTruthy()
  })
})

describe('PromoteAllDialog result', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('names every app with the blocked one first', async () => {
    const apps = [
      { ...plan, status: 'promoted' },
      {
        ...plan,
        source_app: 'api',
        target_app: 'api-prod',
        status: 'blocked',
        reason: 'soak time not reached',
      },
    ]
    vi.stubGlobal(
      'fetch',
      vi.fn((_input: RequestInfo | URL, init?: RequestInit) =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve(
              init?.method === 'POST'
                ? { batch_id: 'b1', apps, promoted: 1, pending: 0 }
                : {
                    apps,
                    env_diff: [],
                    changed: 2,
                    needs_approval: false,
                    needs_confirmation: false,
                  },
            ),
        }),
      ),
    )
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <PromoteAllDialog
            projectId="p1"
            from="e1"
            to="e2"
            fromName="staging"
            toName="production"
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await userEvent.click(screen.getByRole('button'))
    const run = await screen.findByRole('button', {
      name: deploysEn.promoteAll.run,
    })
    await vi.waitFor(() => expect(run).toBeEnabled())
    await userEvent.click(run)
    const links = within(await screen.findByRole('status')).getAllByRole('link')
    expect(links.map((l) => l.getAttribute('href'))).toEqual([
      '/apps/api-prod/deploys',
      '/apps/web-prod/deploys',
    ])
    expect(screen.getByText('soak time not reached')).toBeInTheDocument()
  })

  it('schedules every changed app at the picked time', async () => {
    const fetchMock = vi.fn((_input: RequestInfo | URL, init?: RequestInit) =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve(
            init?.method === 'POST'
              ? {
                  batch_id: 'b1',
                  apps: [{ ...plan, status: 'scheduled' }],
                  promoted: 0,
                  pending: 0,
                  scheduled: 1,
                }
              : {
                  apps: [plan],
                  env_diff: [],
                  changed: 1,
                  needs_approval: true,
                  needs_confirmation: false,
                },
          ),
      }),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <PromoteAllDialog
            projectId="p1"
            from="e1"
            to="e2"
            fromName="staging"
            toName="production"
          />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await userEvent.click(screen.getByRole('button'))
    await userEvent.click(
      await screen.findByRole('checkbox', { name: 'Schedule for later' }),
    )
    expect(
      screen.getByText(deploysEn.promoteAll.scheduleApproval),
    ).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Deploy at'), {
      target: { value: '2099-01-01T03:00' },
    })
    await userEvent.click(
      screen.getByRole('button', { name: deploysEn.promoteAll.scheduleRun }),
    )
    expect(await screen.findByText(/Scheduled: 1/)).toBeInTheDocument()
    const post = fetchMock.mock.calls.find(
      ([, init]) => init?.method === 'POST',
    )
    expect(JSON.parse(post?.[1]?.body as string)).toMatchObject({
      from: 'e1',
      to: 'e2',
      run_at: new Date('2099-01-01T03:00').toISOString(),
    })
  })
})

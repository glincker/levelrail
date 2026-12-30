import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import {
  afterEach,
  beforeEach,
  describe,
  expect,
  it,
  vi,
  type Mock,
} from 'vitest'
import branchDeploysEn from '../locales/en/branchDeploys.json'
import previewsEn from '../locales/en/previews.json'
import { BranchDeploysCard } from './BranchDeploysCard'
import type { BranchDeploys } from '../types/branchDeploy'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      params,
    }: {
      children: React.ReactNode
      params?: { name: string; deployId?: string }
    }) => (
      <a href={`/apps/${params?.name ?? ''}/${params?.deployId ?? ''}`}>
        {children}
      </a>
    ),
  }
})

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['branchDeploys', 'previews'],
  defaultNS: 'branchDeploys',
  resources: {
    en: { branchDeploys: branchDeploysEn, previews: previewsEn },
  },
  interpolation: { escapeValue: false },
})

function urlOf(input: RequestInfo | URL): string {
  if (typeof input === 'string') return input
  if (input instanceof URL) return input.toString()
  return input.url
}

function bodyOf(init?: RequestInit): string {
  return typeof init?.body === 'string' ? init.body : ''
}

function fakeJson(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function fixture(overrides: Partial<BranchDeploys> = {}): BranchDeploys {
  return {
    settings: {
      mode: 'patterns',
      patterns: ['staging'],
      production_branch: 'main',
      idle_ttl_hours: 336,
    },
    deploys: [
      {
        branch: 'staging',
        slug: 'staging',
        deploy_app_id: 'web-br-staging',
        url: 'https://web-br-staging.example.com',
        head_sha: '0123456789abcdef',
        head_message: 'fix login',
        status: 'active',
        created_at: '2026-01-01T00:00:00Z',
        updated_at: '2026-01-01T00:00:00Z',
      },
    ],
    ...overrides,
  }
}

function renderCard() {
  const client = createTestQueryClient()
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={testI18n}>
        <BranchDeploysCard appName="web" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

describe('BranchDeploysCard', () => {
  let fetchMock: Mock<typeof fetch>
  let current: BranchDeploys

  beforeEach(() => {
    current = fixture()
    fetchMock = vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = urlOf(input)
      const method = init?.method ?? 'GET'
      if (method === 'PUT') {
        const body = JSON.parse(bodyOf(init)) as {
          mode: 'off' | 'all' | 'patterns'
          patterns: string[]
        }
        current = {
          ...current,
          settings: { ...current.settings, ...body },
        }
        return Promise.resolve(fakeJson(current))
      }
      if (method === 'DELETE') {
        current = { ...current, deploys: [] }
        return Promise.resolve(fakeJson({}, 204))
      }
      if (url.endsWith('/web-br-staging/deploy-attempts')) {
        return Promise.resolve(
          Response.json([{ id: 'dep_1', status: 'failed' }]),
        )
      }
      if (url.endsWith('/branch-deploys')) {
        return Promise.resolve(fakeJson(current))
      }
      return Promise.resolve(fakeJson({}, 404))
    })
    vi.stubGlobal('fetch', fetchMock)
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists the live deploy with its URL, commit and an open link', async () => {
    renderCard()
    expect(
      await screen.findByText('staging', { selector: 'span' }),
    ).toBeTruthy()
    expect(screen.getByText('https://web-br-staging.example.com')).toBeTruthy()
    expect(screen.getByText(/fix login/)).toBeTruthy()
    const open = screen.getByLabelText('Open the staging deploy')
    expect(open.getAttribute('href')).toBe('https://web-br-staging.example.com')
  })

  it('links a failed deploy to the log of the failed attempt', async () => {
    const [deploy] = fixture().deploys
    if (!deploy) throw new Error('fixture has no deploy')
    current = fixture({
      deploys: [{ ...deploy, status: 'failed', status_reason: 'build broke' }],
    })
    renderCard()
    await waitFor(() => {
      expect(
        screen.getByText(previewsEn.row.logs).closest('a'),
      ).toHaveAttribute('href', '/apps/web-br-staging/dep_1')
    })
  })

  it('refetches when retry is clicked after a failed load', async () => {
    const user = userEvent.setup()
    const serve = fetchMock.getMockImplementation() as typeof fetch
    let failed = false
    fetchMock.mockImplementation((input, init) => {
      if (!failed && urlOf(input).endsWith('/branch-deploys')) {
        failed = true
        return Promise.resolve(fakeJson({ error: 'boom' }, 500))
      }
      return serve(input, init)
    })
    renderCard()
    await user.click(
      await screen.findByRole('button', { name: /actions\.retry|Retry/ }),
    )
    expect(
      await screen.findByText('staging', { selector: 'span' }),
    ).toBeTruthy()
    expect(
      screen.queryByRole('button', { name: /actions\.retry|Retry/ }),
    ).toBeNull()
  })

  it('shows the empty state with guidance when nothing is deployed', async () => {
    current = fixture({
      settings: { ...fixture().settings, mode: 'off', patterns: [] },
      deploys: [],
    })
    renderCard()
    expect(await screen.findByText('No branch deploys yet')).toBeTruthy()
    expect(screen.getByText(/Turn on branch deploys above/)).toBeTruthy()
  })

  it('saves the mode and patterns', async () => {
    const user = userEvent.setup()
    renderCard()
    const box = await screen.findByLabelText('Branches and patterns')
    await user.clear(box)
    await user.type(box, 'feature/*')
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() => {
      const put = fetchMock.mock.calls.find(
        ([, init]) => init?.method === 'PUT',
      )
      expect(put).toBeTruthy()
      expect(JSON.parse(bodyOf(put?.[1]))).toEqual({
        mode: 'patterns',
        patterns: ['feature/*'],
        database_strategy: 'none',
      })
    })
  })

  it('deletes a deploy after confirmation', async () => {
    const user = userEvent.setup()
    renderCard()
    await user.click(
      await screen.findByRole('button', { name: 'Delete the staging deploy' }),
    )
    await user.click(
      await screen.findByRole('button', { name: 'Delete deploy' }),
    )

    await waitFor(() => {
      const del = fetchMock.mock.calls.find(
        ([, init]) => init?.method === 'DELETE',
      )
      expect(del && urlOf(del[0])).toBe(
        '/api/v1/apps/web/branch-deploys/staging',
      )
    })
  })

  it('says so when the databases of a branch could not be read', async () => {
    const [deploy] = fixture().deploys
    if (!deploy) throw new Error('fixture has no deploy')
    current = fixture({ deploys: [{ ...deploy, databases_unknown: true }] })
    const user = userEvent.setup()
    renderCard()
    await user.click(
      await screen.findByRole('button', { name: 'Delete the staging deploy' }),
    )
    expect(
      await screen.findByText(branchDeploysEn.deleteDialog.databasesUnknown),
    ).toBeInTheDocument()
  })

  it('shows a folder sent from a computer as its own kind of row', async () => {
    const [deploy] = fixture().deploys
    if (!deploy) throw new Error('fixture has no deploy')
    current = fixture({
      deploys: [
        {
          ...deploy,
          branch: 'dana/try',
          source: 'local',
          slug: 'local-dana-try-abc123',
          head_message: 'Sent by dana, 4 files',
        },
      ],
    })
    renderCard()
    expect(await screen.findByText('dana/try')).toBeInTheDocument()
    expect(screen.getByText(/Sent by dana, 4 files/)).toBeInTheDocument()
    expect(screen.queryByText('01234567')).not.toBeInTheDocument()
    expect(
      screen.getByText('levelrail-cli deploy --preview --app web'),
    ).toBeInTheDocument()
  })
})

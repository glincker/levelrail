import { QueryClientProvider } from '@tanstack/react-query'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { StatusPage } from './StatusPage'
import i18next from 'i18next'
import { I18nextProvider } from 'react-i18next'
import attentionEn from '@/locales/en/attention.json'
import commonEn from '@/locales/en/common.json'
import dashboardEn from '@/locales/en/dashboard.json'
import type { AttentionItem } from '@/lib/attention'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    Link: ({
      children,
      to,
      ...rest
    }: {
      children?: ReactNode
      to?: string
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={to} {...rest}>
        {children}
      </a>
    ),
  }
})

const silenceRows = vi.fn(() => [] as unknown[])
const useAttentionItems = vi.fn()
vi.mock('@/queries/attention', () => ({
  useAttentionItems: () => useAttentionItems() as unknown,
}))

vi.mock('@/queries/silences', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/queries/silences')>()),
  useSilences: () => ({ data: silenceRows() as unknown }),
  useCreateSilence: () => ({ mutate: vi.fn(), isPending: false }),
  useDeleteSilence: () => ({ mutate: vi.fn(), isPending: false }),
  useSilencePolicy: () => ({ data: undefined }),
}))

// Both sections fetch their own data and have their own tests.
vi.mock('@/components/monitors/MonitorsSection', () => ({
  MonitorsSection: () => null,
}))
vi.mock('@/components/drift/DriftSection', () => ({
  DriftSection: () => null,
}))
vi.mock('@/components/incidents/IncidentsSection', () => ({
  IncidentsSection: () => null,
}))

const mutate = vi.fn()
vi.mock('@/queries/apps', () => ({
  useRestartApp: () => ({ mutate, isPending: false }),
}))

const items: AttentionItem[] = [
  {
    id: 'a',
    severity: 'critical',
    title: 'web is crashing',
    detail: 'restarted 5 times',
    target: { kind: 'app', name: 'web' },
  },
  {
    id: 'n',
    severity: 'warning',
    title: 'node offline',
    detail: 'last seen 1h ago',
    target: { kind: 'node', id: 'n1' },
  },
]

// Only for tests that read real text, the rest assert on keys.
const englishI18n = i18next.createInstance()
void englishI18n.init({
  lng: 'en',
  ns: ['attention', 'common', 'dashboard'],
  defaultNS: 'common',
  resources: {
    en: { attention: attentionEn, common: commonEn, dashboard: dashboardEn },
  },
  interpolation: { escapeValue: false },
})

function renderPage(i18n?: typeof englishI18n) {
  const page = (
    <QueryClientProvider client={createTestQueryClient()}>
      <StatusPage />
    </QueryClientProvider>
  )
  render(i18n ? <I18nextProvider i18n={i18n}>{page}</I18nextProvider> : page)
}

describe('StatusPage', () => {
  afterEach(() => {
    cleanup()
    useAttentionItems.mockReset()
    silenceRows.mockReset()
    silenceRows.mockReturnValue([])
    mutate.mockReset()
  })

  it('shows a loading status', () => {
    useAttentionItems.mockReturnValue({ items: [], isLoading: true })
    renderPage()
    expect(
      screen.getByRole('status', { name: 'Loading status' }),
    ).toBeInTheDocument()
  })

  it('shows the healthy empty state', () => {
    useAttentionItems.mockReturnValue({ items: [], isLoading: false })
    renderPage()
    expect(
      screen.getByText('attention:statusPage.healthyDescription'),
    ).toBeVisible()
  })

  it('keeps recommendations out of the main list in a collapsed advisory block', async () => {
    const advice: AttentionItem[] = [
      {
        id: 'doctor:Backups',
        severity: 'warning',
        title: 'Backups are off',
        detail: 'enable them',
        target: { kind: 'system' },
        class: 'recommendation',
      },
      {
        id: 'update',
        severity: 'warning',
        title: 'New version',
        detail: 'available',
        target: { kind: 'system' },
        class: 'recommendation',
      },
    ]
    useAttentionItems.mockReturnValue({
      items: [...items, ...advice],
      isLoading: false,
    })
    renderPage()
    expect(screen.getAllByRole('listitem')).toHaveLength(2)
    const toggle = screen.getByRole('button', {
      name: 'statusPage.advisory.title',
    })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(screen.queryByText('Backups are off')).not.toBeVisible()
    await userEvent.setup().click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('Backups are off')).toBeVisible()
  })

  it('shows a calm line when only advice remains', () => {
    useAttentionItems.mockReturnValue({
      items: [
        {
          id: 'update',
          severity: 'warning',
          title: 'New version',
          detail: 'available',
          target: { kind: 'system' },
          class: 'recommendation',
        },
      ],
      isLoading: false,
    })
    renderPage()
    expect(screen.getByText('statusPage.nothingNeedsAttention')).toBeVisible()
    expect(
      screen.getByRole('button', {
        name: 'statusPage.advisory.title',
      }),
    ).toBeVisible()
  })

  it('renders items with severity and uniquely named actions', async () => {
    useAttentionItems.mockReturnValue({ items, isLoading: false })
    renderPage(englishI18n)
    expect(screen.getAllByRole('listitem')).toHaveLength(2)
    expect(screen.getByText('critical')).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'View logs for web' }),
    ).toBeVisible()
    expect(screen.getByRole('link', { name: 'Open node n1' })).toBeVisible()
    await userEvent
      .setup()
      .click(screen.getByRole('button', { name: 'Restart web' }))
    expect(mutate).toHaveBeenCalledWith('web', expect.any(Object))
  })

  it('does not claim all is well when a source failed, and can recheck', async () => {
    const refresh = vi.fn()
    useAttentionItems.mockReturnValue({
      items: [],
      isLoading: false,
      incomplete: true,
      checkedAt: Date.UTC(2026, 0, 2),
      refresh,
    })
    renderPage()
    expect(screen.getByRole('alert')).toBeVisible()
    expect(screen.queryByText('statusPage.nothingNeedsAttention')).toBeNull()
    await userEvent
      .setup()
      .click(screen.getByRole('button', { name: /refresh/ }))
    expect(refresh).toHaveBeenCalled()
  })

  it('links the server named fix and the disk cleanup', () => {
    useAttentionItems.mockReturnValue({
      items: [
        {
          id: 'app:web',
          severity: 'critical',
          title: 'web: no port',
          detail: 'd',
          target: { kind: 'app', name: 'web' },
          fix: { label: 'Set the port', to: '/apps/web/settings' },
        },
        {
          id: 'disk',
          severity: 'warning',
          title: 'Disk space is low',
          detail: 'd',
          target: { kind: 'system' },
        },
      ],
      isLoading: false,
    })
    renderPage()
    expect(screen.getByRole('link', { name: 'Set the port' })).toHaveAttribute(
      'href',
      '/apps/web/settings',
    )
    expect(
      screen.getByRole('link', { name: /action\.cleanup/ }),
    ).toHaveAttribute('href', '/storage')
  })

  it.each(['doctor:code_a', 'doctor:Alpha'])(
    'hides a doctor row silenced under %s',
    (key) => {
      silenceRows.mockReturnValue([
        {
          id: 's1',
          issue_key: key,
          created_by: 'me',
          created_at: '2026-01-01T00:00:00Z',
          expired: false,
        },
      ])
      useAttentionItems.mockReturnValue({
        items: [
          {
            id: 'doctor:Alpha',
            legacyIds: ['doctor:code_a'],
            severity: 'warning',
            title: 'Alpha check',
            detail: 'd',
            target: { kind: 'system' },
          },
        ],
        isLoading: false,
      })
      renderPage()
      expect(screen.queryByRole('link', { name: /Alpha/ })).toBeNull()
      expect(screen.getByText('silence.sectionTitle')).toBeInTheDocument()
    },
  )
})

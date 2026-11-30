import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { EmergencyLockBanner } from './EmergencyLockBanner'
import emergencyEn from '../../locales/en/emergencyLock.json'
import commonEn from '../../locales/en/common.json'
import { createTestQueryClient } from '@/test/testQueryClient'

let mockPath = '/'
let mockRoot = true

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => (
    <a href="/security?tab=policy">{children}</a>
  ),
  useRouterState: ({
    select,
  }: {
    select: (s: { location: { pathname: string } }) => boolean
  }) => select({ location: { pathname: mockPath } }),
}))
vi.mock('../../hooks/useIsRoot', () => ({ useIsRoot: () => mockRoot }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['emergencyLock', 'common'],
  defaultNS: 'emergencyLock',
  resources: { en: { emergencyLock: emergencyEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
  mockPath = '/'
  mockRoot = true
})

function stubLock(body: unknown) {
  const fetchMock = vi.fn((input: string) =>
    Promise.resolve(
      new Response(JSON.stringify(input.includes('users') ? [] : body), {
        status: 200,
        headers: { 'Content-Type': 'application/json' },
      }),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderBanner() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <EmergencyLockBanner />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

const LOCKED = {
  locked: true,
  reason: 'leaked token',
  locked_by: 'u1',
  locked_at: '2026-11-30T10:00:00Z',
}

describe('EmergencyLockBanner', () => {
  it('shows who, when, why and the way to unlock while locked', async () => {
    stubLock(LOCKED)
    renderBanner()
    expect(
      await screen.findByText('Emergency lock is on. Deploys are frozen.'),
    ).toBeInTheDocument()
    expect(screen.getByText(/Locked by u1 on/)).toBeInTheDocument()
    expect(screen.getByText('Reason: leaked token')).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Review and unlock' }),
    ).toBeInTheDocument()
  })

  it('stays out of the way on the security page itself', async () => {
    mockPath = '/security'
    stubLock(LOCKED)
    renderBanner()
    await screen.findByText('Emergency lock is on. Deploys are frozen.')
    expect(screen.queryByRole('link')).toBeNull()
  })

  it('renders nothing when unlocked, and never asks a non-root', async () => {
    const fetchMock = stubLock({ locked: false })
    const { container, unmount } = renderBanner()
    await vi.waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(container).toBeEmptyDOMElement()
    unmount()

    fetchMock.mockClear()
    mockRoot = false
    const second = renderBanner()
    expect(second.container).toBeEmptyDOMElement()
    expect(
      fetchMock.mock.calls.some(([u]) => String(u).includes('emergency-lock')),
    ).toBe(false)
  })
})

import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import appContainersEn from '../../locales/en/appContainers.json'
import commonEn from '../../locales/en/common.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { AppContainerChanges } from '../../types/containerChanges'
import { ContainerChangesCard } from './ContainerChangesCard'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['appContainers', 'common'],
  defaultNS: 'appContainers',
  resources: { en: { appContainers: appContainersEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

function result(over: Partial<AppContainerChanges> = {}): AppContainerChanges {
  return {
    app: 'web',
    status: 'nothing_flagged',
    suspicious: 0,
    unchecked: 0,
    containers: [
      {
        id: 'abc',
        name: 'web-1',
        total: 3,
        suspicious: 0,
        noise: 2,
        omitted: 0,
        unchecked: 0,
        truncated: false,
        entries: [
          { path: '/srv/a', kind: 'added', suspicious: false, reasons: [] },
        ],
      },
    ],
    ...over,
  }
}

function stubApi(body: unknown, status = 200) {
  const fetchMock = vi.fn((url: string) =>
    Promise.resolve(
      url.endsWith('/container-changes')
        ? new Response(JSON.stringify(body), { status })
        : new Response(JSON.stringify({ name: 'web' })),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderCard() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <ContainerChangesCard name="web" containerIds={['abc']} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

function check() {
  fireEvent.click(
    screen.getByRole('button', { name: 'Check for changed files' }),
  )
}

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => true }),
}))

describe('ContainerChangesCard', () => {
  it('does not call the API until asked, and never says clean', async () => {
    const fetchMock = stubApi(result())
    renderCard()
    expect(fetchMock).not.toHaveBeenCalled()
    check()
    expect(await screen.findByText('Nothing flagged')).toBeInTheDocument()
    expect(document.body.textContent).not.toMatch(/\b(clean|safe)\b/i)
    expect(
      screen.getByRole('button', { name: /1 other change/ }),
    ).toHaveAttribute('aria-expanded', 'false')
    expect(screen.getByText('2 routine, names hidden')).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: /Restart/ })).toBeNull()
  })

  it('treats unchecked files as incomplete', async () => {
    stubApi(result({ unchecked: 4 }))
    renderCard()
    check()
    expect(await screen.findByText('Not fully checked')).toBeInTheDocument()
    expect(screen.queryByText('Nothing flagged')).toBeNull()
  })

  it('shows reasons and confirms before restarting', async () => {
    const data = result({ status: 'suspicious', suspicious: 1 })
    data.containers[0]?.entries.unshift({
      path: '/usr/bin/x‮',
      kind: 'added',
      suspicious: true,
      reasons: ['system_binary'],
    })
    const fetchMock = stubApi(data)
    renderCard()
    check()
    expect(await screen.findByText('System program')).toBeInTheDocument()
    expect(screen.getByText('/usr/bin/x\\u{202e}')).toBeInTheDocument()
    expect(screen.getByText(/Investigate first/)).toBeInTheDocument()
    fireEvent.click(
      await screen.findByRole('button', {
        name: 'Restart to replace containers',
      }),
    )
    expect(await screen.findByRole('dialog')).toBeInTheDocument()
    expect(fetchMock.mock.calls.some(([url]) => url.endsWith('/restart'))).toBe(
      false,
    )
  })

  it.each([
    [409, 'app has no running container', 'No running container to compare.'],
    [
      501,
      'container changes are not supported on remote nodes yet',
      'Not supported for apps on remote nodes yet.',
    ],
    [502, 'could not list the containers', /could not list the containers/i],
  ])('explains a %i response', async (status, message, shown) => {
    stubApi({ error: message }, status)
    renderCard()
    check()
    expect(await screen.findByText(shown)).toBeInTheDocument()
  })

  it('applies the lock-down only after a confirm, then offers undo', async () => {
    const fetchMock = stubApi(
      result({
        lockdown: {
          available: true,
          age_seconds: 9000,
          min_age_seconds: 60,
          tmpfs: ['/run'],
          volumes: [],
          blocked: [],
          truncated: false,
        },
      }),
    )
    const applied = () =>
      fetchMock.mock.calls.some(([url]) => url.endsWith('/lockdown'))
    renderCard()
    check()
    fireEvent.click(await screen.findByRole('button', { name: 'Apply' }))
    expect(await screen.findByRole('dialog')).toHaveTextContent('/run')
    expect(applied()).toBe(false)
    fetchMock.mockImplementation(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            app: 'web',
            previous: { revision: 'r', read_only_rootfs: null, tmpfs: null },
          }),
        ),
      ),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Apply and recreate' }))
    expect(
      await screen.findByRole('button', { name: 'Undo' }),
    ).toBeInTheDocument()
  })
})

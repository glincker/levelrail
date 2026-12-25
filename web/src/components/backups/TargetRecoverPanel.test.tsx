import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import backupKeysEn from '../../locales/en/backupKeys.json'
import type { BackupTarget } from '../../types/backupTarget'
import { TargetRecoverPanel } from './TargetRecoverPanel'

vi.mock('@tanstack/react-router', () => ({
  useBlocker: () => ({ status: 'idle' }),
  Link: ({ children }: { children?: React.ReactNode }) => (
    <a href="/recover">{children}</a>
  ),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['backupKeys'],
  defaultNS: 'backupKeys',
  resources: { en: { backupKeys: backupKeysEn } },
  interpolation: { escapeValue: false },
})

const target = { id: 't1', name: 'offsite' } as BackupTarget

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), { status })

function stubFetch(status: string, testError?: string) {
  let rows = [
    { id: 'a1', target_id: 't1', status, started_at: '2026-01-01T00:00:00Z' },
  ]
  const fetchMock = vi.fn((url: string, init?: RequestInit) => {
    const path = url.split('?')[0] ?? ''
    if (path.endsWith('/test')) {
      return Promise.resolve(
        testError
          ? json({ error: testError }, 400)
          : new Response(null, { status: 204 }),
      )
    }
    if (path === '/api/v1/backups/coverage') {
      return Promise.resolve(
        json({ resources: [{ kind: 'database', name: 'a' }] }),
      )
    }
    if (path === '/api/v1/apps') return Promise.resolve(json([]))
    if (init?.method === 'POST') {
      const next = {
        id: 'a2',
        target_id: 't1',
        status: 'succeeded',
        started_at: '2026-01-02T00:00:00Z',
      }
      rows = [next, ...rows]
      return Promise.resolve(json(next, 202))
    }
    return Promise.resolve(json(rows))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

function renderPanel() {
  return render(
    <I18nextProvider i18n={testI18n}>
      <TargetRecoverPanel target={target} token={1} />
    </I18nextProvider>,
  )
}

describe('TargetRecoverPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('lists the failed backup and runs it', async () => {
    const user = userEvent.setup()
    stubFetch('failed')
    renderPanel()

    expect(
      await screen.findByText(
        'The last backup of 1 item failed on this target.',
      ),
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Back them up now' }))
    expect(await screen.findByText('backed up')).toBeInTheDocument()
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })

  it('shows nothing extra when nothing failed', async () => {
    stubFetch('succeeded')
    const { container } = renderPanel()
    await waitFor(() => {
      expect(container).toBeEmptyDOMElement()
    })
  })

  it('says nothing was started when the test fails', async () => {
    const fetchMock = stubFetch('failed', 'bad key')
    renderPanel()

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'The target still fails its test, so nothing was started: bad key',
    )
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})

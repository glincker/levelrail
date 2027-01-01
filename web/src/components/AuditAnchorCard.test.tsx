import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AuditAnchorCard } from './AuditAnchorCard'
import auditEn from '../locales/en/auditLog.json'
import commonEn from '../locales/en/common.json'
import { unreadableFile } from '../test/badFiles'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['auditLog'],
  defaultNS: 'auditLog',
  resources: { en: { auditLog: auditEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

function mockStatus(status: number, body: object) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(body), { status })),
    ),
  )
}

function renderCard() {
  return render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <AuditAnchorCard />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

const base = {
  enabled: true,
  last_exported_seq: 42,
  last_exported_at: '2026-11-01T10:00:00Z',
  exported: 40,
  failed: 2,
  dropped: 1,
  queued: 3,
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AuditAnchorCard', () => {
  it('shows Off with a link to the setting', async () => {
    mockStatus(200, { ...base, enabled: false })
    renderCard()
    expect(await screen.findByText('Off')).toBeInTheDocument()
    expect(
      screen.getByRole('link', { name: 'Set the anchor webhook' }),
    ).toBeInTheDocument()
  })

  it('shows counts, sequence and the last error when exporting', async () => {
    mockStatus(200, { ...base, last_error: 'webhook returned 500' })
    renderCard()
    expect(await screen.findByText('Exporting')).toBeInTheDocument()
    expect(screen.getByText(/Last exported sequence 42/)).toBeInTheDocument()
    expect(screen.getByText('Queued')).toBeInTheDocument()
    expect(screen.getByText(/webhook returned 500/)).toBeInTheDocument()
  })

  it('omits the error callout when there is none', async () => {
    mockStatus(200, base)
    renderCard()
    await screen.findByText('Exporting')
    expect(screen.queryByText('Last error')).not.toBeInTheDocument()
  })

  it('uploads a picked file only on click and reports a mismatch', async () => {
    const report = {
      ok: false,
      checked: 1,
      matched: 0,
      compacted: 0,
      unverified: 0,
      live_head: 9,
      problems: [{ seq: 3, reason: 'hash differs' }],
    }
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >((url) =>
      Promise.resolve(
        Response.json(url.endsWith('anchor-check') ? report : base),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    renderCard()
    const input = await screen.findByLabelText('Check a saved file')
    const line = '{"v":1,"seq":3,"hash":"a","at":"t","sig":"s"}\n'
    fireEvent.change(input, {
      target: { files: [new File([line], 'a.jsonl')] },
    })
    const send = await screen.findByRole('button', { name: /^Check heads/ })
    expect(fetchMock.mock.calls.some((c) => c[0].endsWith('check'))).toBe(false)
    fireEvent.click(send)
    expect(await screen.findByText(/hash differs/)).toBeInTheDocument()
  })

  it('refuses an oversize file before sending', async () => {
    mockStatus(200, base)
    renderCard()
    const input = await screen.findByLabelText('Check a saved file')
    const big = new File(['x'], 'big.jsonl')
    Object.defineProperty(big, 'size', { value: 9 << 20 })
    fireEvent.change(input, { target: { files: [big] } })
    expect(await screen.findByRole('alert')).toHaveTextContent('larger than')
  })

  it('says so when the picked file cannot be read', async () => {
    mockStatus(200, base)
    renderCard()
    const input = await screen.findByLabelText('Check a saved file')
    fireEvent.change(input, {
      target: { files: [unreadableFile('gone.jsonl')] },
    })
    expect(await screen.findByRole('alert')).toHaveTextContent(
      'gone.jsonl could not be read.',
    )
    expect(screen.queryByRole('button', { name: /^Check heads/ })).toBeNull()
  })

  it.each([403, 404])('hides the card on %i', async (code) => {
    mockStatus(code, { error: 'nope' })
    const { container } = renderCard()
    await new Promise((r) => setTimeout(r, 50))
    expect(container.querySelector('section')).toBeNull()
  })
})

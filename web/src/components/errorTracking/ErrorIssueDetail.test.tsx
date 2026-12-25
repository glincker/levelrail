import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { ErrorIssueDetail } from './ErrorIssueDetail'
import commonEn from '../../locales/en/common.json'
import errorsEn from '../../locales/en/errors.json'
import { BrandContext } from '../../lib/brandContext'
import type { Brand } from '../../types/brand'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@/components/ui/toast', () => ({ toast: { add: vi.fn() } }))
vi.mock('./SuspectCommits', () => ({ default: () => null }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['errors', 'common'],
  defaultNS: 'errors',
  resources: { en: { errors: errorsEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

function renderDetail(event: Record<string, unknown>) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            issue: { fingerprint: 'fp1', status: 'open' },
            events: [{ event_id: 'e1', timestamp_ns: 1, ...event }],
          }),
          { status: 200, headers: { 'Content-Type': 'application/json' } },
        ),
      ),
    ),
  )
  render(
    <BrandContext value={{ CLIShortName: 'rail' } as Brand}>
      <I18nextProvider i18n={testI18n}>
        <QueryClientProvider client={createTestQueryClient()}>
          <ErrorIssueDetail app="web" fingerprint="fp1" />
        </QueryClientProvider>
      </I18nextProvider>
    </BrandContext>,
  )
}

describe('ErrorIssueDetail stack', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('marks mapped frames and shows no hint', async () => {
    renderDetail({
      release: 'v1',
      exceptions: [
        {
          type: 'Error',
          frames: [
            {
              function: 'boom',
              filename: 'src/a.ts',
              lineno: 3,
              colno: 5,
              source_mapped: true,
            },
          ],
        },
      ],
    })
    expect(await screen.findByText(/boom \(src\/a\.ts:3:5\)/)).toBeTruthy()
    expect(screen.getByText('source map')).toBeTruthy()
    expect(screen.queryByText(/sourcemaps upload/)).toBeNull()
  })

  it('gives the upload command with a quoted release', async () => {
    renderDetail({
      release: 'web 1; rm',
      exceptions: [{ type: 'Error', frames: [{ filename: 'app.js' }] }],
      missing_source_maps: ['app.js'],
    })
    const code = await screen.findByRole('group', { name: /command/i })
    expect(code.textContent).toContain(
      "rail apps errors sourcemaps upload web ./dist --release 'web 1; rm'",
    )
  })

  it('asks for a release when the event has none', async () => {
    renderDetail({ exceptions: [], missing_source_maps: ['app.js'] })
    expect(await screen.findByText(/no release/i)).toBeTruthy()
    expect(screen.queryByText(/sourcemaps upload/)).toBeNull()
  })
})

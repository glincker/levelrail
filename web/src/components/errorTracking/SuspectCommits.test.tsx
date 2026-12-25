import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import SuspectCommits from './SuspectCommits'
import commonEn from '../../locales/en/common.json'
import errorsEn from '../../locales/en/errors.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('./SuspectRollback', () => ({
  SuspectRollback: ({ previousId }: { previousId: string }) => (
    <span>{`rollback:${previousId}`}</span>
  ),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['errors', 'common'],
  resources: { en: { errors: errorsEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

const deploy = {
  deploy_id: 'dep-2',
  image: 'web:2',
  live_at: '2026-01-01T00:00:00Z',
}

function renderSuspects(live: boolean) {
  const body = {
    fingerprint: 'fp1',
    matched_by: 'time',
    deploy: { ...deploy, live },
    previous: { ...deploy, deploy_id: 'dep-1', live: false },
    commits: [
      {
        sha: 'bbbbbbbbbb',
        summary: 'fix: total',
        likely: true,
        files: ['src/total.ts'],
        url: 'https://git.test/b',
      },
      {
        sha: 'cccccccccc',
        summary: 'docs',
        likely: false,
        url: 'javascript:alert(1)',
      },
    ],
    commits_total: 2,
    stack_files: [],
    notes: [
      { code: 'no_match', message: 'server text' },
      { code: 'brand_new', message: 'fallback text' },
    ],
    markdown: '## Error',
  }
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(body)))),
  )
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <SuspectCommits app="web" fingerprint="fp1" />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

describe('SuspectCommits', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('marks likely commits, links only web addresses and translates notes', async () => {
    renderSuspects(true)
    const link = await screen.findByRole('link', { name: 'bbbbbbb' })
    expect(link.getAttribute('href')).toBe('https://git.test/b')
    expect(screen.queryByRole('link', { name: 'ccccccc' })).toBeNull()
    expect(screen.getAllByText('Likely')).toHaveLength(1)
    expect(screen.getByText(errorsEn.suspects.notes.no_match)).toBeTruthy()
    expect(screen.getByText('fallback text')).toBeTruthy()
    expect(screen.getByText('rollback:dep-1')).toBeTruthy()
  })

  it('offers no rollback once another deploy is live', async () => {
    renderSuspects(false)
    await screen.findByText('fix: total')
    expect(screen.queryByText(/^rollback:/)).toBeNull()
  })
})

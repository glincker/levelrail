import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../../test/NewSurfacesProviders'
import { jsonResponse, newSurfacesI18n } from '../../test/newSurfacesI18n'
import languageVersionsEn from '../../locales/en/languageVersions.json'
import LanguageVersionCard from './LanguageVersionCard'

const version = {
  app: 'web',
  status: 'expired',
  checked_on: '2026-12-24',
  stale: false,
  notes: [],
  runtimes: [
    {
      product: 'node',
      name: 'Node.js',
      version: '16',
      cycle: '16',
      status: 'expired',
      ends_on: '2023-09-11',
      source: 'repository',
      where: '.nvmrc',
      dates_from: '',
      targets: ['22', '24'],
    },
  ],
  change: {
    product: 'node',
    from: '16',
    to: '22',
    repo: 'acme/web',
    digest: 'reviewed-digest',
    files: [{ path: '.nvmrc', diff: [{ op: '+', text: 'v22', line: 1 }] }],
    kept: [],
    images: [],
  },
}

newSurfacesI18n.addResourceBundle('en', 'languageVersions', languageVersionsEn)

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('LanguageVersionCard', () => {
  it('opens a pull request with the digest of the change shown', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) =>
      Promise.resolve(
        jsonResponse(
          init?.method === 'POST'
            ? {
                pull_request: { number: 7, url: 'https://example.test/7' },
                branch: 'b',
                already_open: false,
              }
            : url.includes('language-version')
              ? version
              : {},
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <NewSurfacesProviders>
        <LanguageVersionCard appName="web" />
      </NewSurfacesProviders>,
    )
    fireEvent.click(await screen.findByRole('button', { name: /review/i }))
    expect(await screen.findByText('+ v22')).toBeTruthy()
    fireEvent.click(
      await screen.findByRole('button', { name: /open .*pull request/i }),
    )
    await waitFor(() => {
      const post = fetchMock.mock.calls.find((c) => c[1]?.method === 'POST')
      expect(post?.[1]?.body).toContain('reviewed-digest')
    })
  })
})

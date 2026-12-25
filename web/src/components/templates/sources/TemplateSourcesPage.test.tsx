import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, expect, it, vi } from 'vitest'
import en from '../../../locales/en/templateSources.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import TemplateSourcesPage from './TemplateSourcesPage'
import { isSshUrl, nameFromUrl } from './sourceUrl'

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'admin', can: () => true }),
}))
vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({ children }: { children: ReactNode }) => <>{children}</>,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['templateSources'],
  defaultNS: 'templateSources',
  resources: { en: { templateSources: en } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
})

const source = {
  name: 'acme',
  git_url: 'https://git.example.com/acme/templates.git',
  status: 'ok',
  last_sync: '2026-01-01T00:00:00Z',
  created_at: '2026-01-01T00:00:00Z',
  templates: 1,
}
const entry = (id: string, hash: string, review: string) => ({
  source: 'acme',
  id: `acme/${id}`,
  name: id,
  content_hash: hash,
  review,
})

it('shows what a sync changed and approves the hash of the text on screen', async () => {
  let rows = [entry('blog', 'old', 'approved'), entry('gone', 'g', 'approved')]
  const approvals: { url: string; body: unknown }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const json = (v: unknown) =>
        Promise.resolve(new Response(JSON.stringify(v)))
      if (url.includes('/settings/runtime')) {
        return json({
          settings: [{ key: 'templates.sources_enabled', value: true }],
        })
      }
      if (url.endsWith('/sync')) {
        rows = [
          entry('blog', 'new', 'needs_review'),
          entry('wiki', 'w', 'needs_review'),
        ]
        return json({ source, skipped: null })
      }
      if (url.endsWith('/approve')) {
        approvals.push({ url, body: JSON.parse(init?.body as string) })
        return Promise.resolve(new Response(null, { status: 204 }))
      }
      if (url.endsWith('/templates/blog')) {
        return json({
          id: 'acme/blog',
          content_hash: 'shown-hash',
          review: 'needs_review',
          manifest: 'name: blog',
          compose: 'services: {}',
          flags: [{ file: 'compose', line: 5, name: 'API_TOKEN' }],
        })
      }
      if (url.endsWith('/templates')) return json(rows)
      return json([source])
    }),
  )
  const user = userEvent.setup()
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <TemplateSourcesPage />
      </QueryClientProvider>
    </I18nextProvider>,
  )

  await user.click(await screen.findByRole('button', { name: en.sync.action }))
  const status = await screen.findByRole('status')
  expect(status).toHaveTextContent(`${en.sync.added} acme/wiki`)
  expect(status).toHaveTextContent(`${en.sync.changed} acme/blog`)
  expect(status).toHaveTextContent(`${en.sync.removed} acme/gone`)

  await user.click(
    await screen.findByRole('button', { name: 'Review acme/blog' }),
  )
  expect(await screen.findByText('API_TOKEN')).toBeInTheDocument()
  expect(screen.getByText(en.review.flagged)).toBeInTheDocument()
  await user.click(
    await screen.findByRole('button', { name: en.review.approve }),
  )
  await waitFor(() =>
    expect(approvals).toEqual([
      {
        url: '/api/v1/templates/sources/acme/templates/blog/approve',
        body: { content_hash: 'shown-hash' },
      },
    ]),
  )
})

it('derives a valid name and spots ssh addresses', () => {
  expect(nameFromUrl('https://github.com/Acme/My_Templates.git/')).toBe(
    'my-templates',
  )
  expect(isSshUrl('git@github.com:acme/t.git')).toBe(true)
  expect(isSshUrl('https://github.com/acme/t.git')).toBe(false)
})

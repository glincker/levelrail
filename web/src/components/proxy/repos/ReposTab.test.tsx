import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import proxyRepos from '../../../locales/en/proxyRepos.json'
import { jsonResponse } from '../../../test/proxyTestUtils'
import { ReposTab } from './ReposTab'
import { connectionsFor, pathError, urlError } from './validate'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['proxyRepos'],
  defaultNS: 'proxyRepos',
  resources: { en: { proxyRepos } },
  interpolation: { escapeValue: false },
})

const repo = {
  id: '1',
  name: 'edge',
  repo_url: 'https://git.example.com/ops/edge.git',
  branch: 'main',
  path: 'nginx',
  engine: 'nginx',
  last_error: '',
  latest: {
    id: 'r1',
    commit: 'abcdef123456',
    verdict: 'could_not_check',
    findings: [{ message: 'no certificate to load' }],
  },
}

function renderTab() {
  const fetchMock = vi.fn<
    (url: string, init?: RequestInit) => Promise<Response>
  >(() => Promise.resolve(jsonResponse([repo])))
  vi.stubGlobal('fetch', fetchMock)
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={client}>
        <ReposTab />
      </QueryClientProvider>
    </I18nextProvider>,
  )
  return fetchMock
}

const writes = (fetchMock: ReturnType<typeof renderTab>) =>
  fetchMock.mock.calls.filter(([, init]) => init?.method)

describe('ReposTab', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('never shows an unfinished check as a pass', async () => {
    renderTab()
    expect(
      await screen.findByText(proxyRepos.verdict.could_not_check),
    ).toBeInTheDocument()
    expect(
      screen.getByText(proxyRepos.explain.could_not_check),
    ).toBeInTheDocument()
    expect(screen.queryByText(proxyRepos.verdict.passed)).toBeNull()
  })

  it('shows what disconnect removes and deletes nothing on cancel', async () => {
    const fetchMock = renderTab()
    await userEvent.click(
      await screen.findByRole('button', { name: proxyRepos.disconnect }),
    )
    const dialog = await screen.findByRole('dialog')
    expect(dialog).toHaveTextContent(repo.repo_url)
    await userEvent.click(
      within(dialog).getByRole('button', { name: /cancel/i }),
    )
    expect(writes(fetchMock)).toHaveLength(0)
  })

  it('keeps the wizard on step one until the address is safe to fetch', async () => {
    const fetchMock = renderTab()
    await screen.findByText(proxyRepos.verdict.could_not_check)
    await userEvent.click(
      screen.getByRole('button', { name: proxyRepos.connect }),
    )
    const dialog = await screen.findByRole('dialog')
    await userEvent.type(
      within(dialog).getByLabelText(proxyRepos.field.repo_url),
      'http://git.example.com/ops/edge.git',
    )
    await userEvent.type(
      within(dialog).getByLabelText(proxyRepos.field.name),
      'edge',
    )
    await userEvent.click(
      within(dialog).getByRole('button', { name: proxyRepos.next }),
    )
    expect(dialog).toHaveTextContent(proxyRepos.invalid.repo_url)
    expect(dialog).toHaveTextContent(proxyRepos.invalid.nameTaken)
    expect(within(dialog).queryByLabelText(proxyRepos.field.branch)).toBeNull()
    expect(writes(fetchMock)).toHaveLength(0)
  })
})

describe('repository validation', () => {
  it('offers a credential only on its own host', () => {
    const conn = { id: 'c', instance_url: 'https://git.example.com' }
    const list = [conn] as unknown as Parameters<typeof connectionsFor>[1]
    expect(
      connectionsFor('https://git.example.com/a/b.git', list),
    ).toHaveLength(1)
    expect(
      connectionsFor('https://git.example.com.evil.test/a/b.git', list),
    ).toHaveLength(0)
    expect(
      connectionsFor('https://git.example.com:8443/a/b.git', list),
    ).toHaveLength(0)
  })

  it('refuses addresses and paths the server refuses', () => {
    expect(urlError('https://user:pw@git.example.com/a.git')).not.toBeNull()
    expect(urlError('https://git.example.com/a.git')).toBeNull()
    expect(pathError('nginx/../..')).not.toBeNull()
    expect(pathError('/etc/nginx')).not.toBeNull()
    expect(pathError('deploy/nginx')).toBeNull()
  })
})

import { render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import type { ReactNode } from 'react'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { RollbackImpactPanel } from './RollbackImpactPanel'
import deploysEn from '../locales/en/deploys.json'
import deployDetailEn from '../locales/en/deployDetail.json'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/">{children}</a>,
}))
const compare = vi.hoisted(() => ({ isError: false, refetch: vi.fn() }))
vi.mock('../queries/deployCompare', () => ({
  useDeployCompareQuery: () => ({
    data: undefined,
    isPending: false,
    isError: compare.isError,
    refetch: compare.refetch,
  }),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['deploys'],
  defaultNS: 'deploys',
  resources: { en: { deploys: deploysEn, deployDetail: deployDetailEn } },
  interpolation: { escapeValue: false },
})

function renderPanel(status: number, body: unknown, enabled = true) {
  const fetchMock = vi.fn(() =>
    Promise.resolve({
      ok: status < 300,
      status,
      json: () => Promise.resolve(body),
    } as unknown as Response),
  )
  vi.stubGlobal('fetch', fetchMock)
  const client = createTestQueryClient()
  render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={client}>
        <RollbackImpactPanel
          appName="api"
          targetDeployId="d1"
          enabled={enabled}
        />
      </QueryClientProvider>
    </I18nextProvider>,
  )
  return { fetchMock, client }
}

describe('RollbackImpactPanel auto deploy warning', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it.each([
    ['push', /next push will replace/],
    ['release', /next release will replace/],
  ])('warns when auto deploy is on %s', async (mode, text) => {
    renderPanel(200, { trigger_mode: mode })
    expect(await screen.findByRole('alert')).toHaveTextContent(text)
    expect(screen.getByRole('link')).toHaveTextContent('Turn auto deploy off')
  })

  it.each([
    ['auto deploy is off', 200, { trigger_mode: 'manual' }],
    ['the app has no git source', 404, {}],
  ])('stays quiet when %s', async (_name, status, body) => {
    const { fetchMock, client } = renderPanel(status, body)
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
      expect(client.isFetching()).toBe(0)
    })
    expect(screen.queryByRole('alert')).toBeNull()
  })

  it('says when the comparison failed and retries it', async () => {
    compare.isError = true
    renderPanel(404, {})
    const retry = await screen.findByRole('button', { name: 'Retry' })
    expect(screen.getByText('Could not compare with that deploy')).toBeTruthy()
    retry.click()
    expect(compare.refetch).toHaveBeenCalled()
    compare.isError = false
  })

  it('asks for nothing until the dialog is open', () => {
    const { fetchMock } = renderPanel(200, { trigger_mode: 'push' }, false)
    expect(fetchMock).not.toHaveBeenCalled()
  })
})

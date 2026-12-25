import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import branchDeploysEn from '../locales/en/branchDeploys.json'
import commonEn from '../locales/en/common.json'
import newAppEn from '../locales/en/newApp.json'
import type { GitSourceResource } from '../types/gitSource'
import NewPreviewDialog from './NewPreviewDialog'
import { createTestQueryClient } from '@/test/testQueryClient'

// The upload goes through XMLHttpRequest for its progress, which the fetch stub cannot see.
const uploadSiteZip = vi.hoisted(() => vi.fn())
vi.mock('../queries/dropDeploy', () => ({ uploadSiteZip }))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['branchDeploys', 'newApp', 'common'],
  defaultNS: 'branchDeploys',
  resources: {
    en: { branchDeploys: branchDeploysEn, newApp: newAppEn, common: commonEn },
  },
  interpolation: { escapeValue: false },
})

function fakeJson(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    json: () => Promise.resolve(body),
  } as unknown as Response
}

const fetchMock =
  vi.fn<(url: string, init?: RequestInit) => Promise<Response>>()

/** Answers the reads of the images form; null means no repository is connected. */
function serve(source: Partial<GitSourceResource> | null) {
  fetchMock.mockImplementation((url, init) => {
    if (init?.method === 'POST') return Promise.resolve(fakeJson({}, 201))
    if (url.endsWith('/git-source')) {
      return Promise.resolve(source ? fakeJson(source) : fakeJson({}, 404))
    }
    if (url.endsWith('/preview-policy')) {
      return Promise.resolve(fakeJson({ exclude_services: ['docs'] }))
    }
    return Promise.resolve(fakeJson({ error: 'not found' }, 404))
  })
}

function posted(): { url: string; body: unknown } | undefined {
  const call = fetchMock.mock.calls.find(([, init]) => init?.method === 'POST')
  if (!call) return undefined
  const body = call[1]?.body
  return {
    url: call[0],
    body: typeof body === 'string' ? (JSON.parse(body) as unknown) : undefined,
  }
}

function open(grouped = false) {
  const onClose = vi.fn()
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <NewPreviewDialog appName="web" grouped={grouped} onClose={onClose} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return onClose
}

const submit = () => screen.getByRole('button', { name: 'Start preview' })

beforeEach(() => {
  uploadSiteZip.mockResolvedValue({ hash: 'abc123', file_count: 1 })
  vi.stubGlobal('fetch', fetchMock)
  serve(null)
})

afterEach(() => {
  vi.unstubAllGlobals()
  fetchMock.mockReset()
  uploadSiteZip.mockReset()
})

describe('NewPreviewDialog folder', () => {
  it('uploads a zip and starts a preview of it', async () => {
    const onClose = open()
    expect(submit()).toBeDisabled()
    const zip = new File(['zip'], 'site.zip')
    fireEvent.change(screen.getByTestId('site-zip-input'), {
      target: { files: [zip] },
    })
    await userEvent.click(submit())
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(uploadSiteZip).toHaveBeenCalledWith('web', zip, expect.any(Function))
    expect(posted()).toEqual({
      url: '/api/v1/apps/web/branch-deploys/local',
      body: { name: 'try', upload_hash: 'abc123', build: { type: '' } },
    })
  })

  it('leaves secret files out and refuses a folder with nothing else', () => {
    open()
    const input = screen.getByTestId('site-folder-input')
    fireEvent.change(input, {
      target: { files: [new File(['a'], '.env'), new File(['b'], 'app.js')] },
    })
    expect(
      screen.getByText('Files left out because they usually hold secrets: 1'),
    ).toBeInTheDocument()
    expect(submit()).toBeEnabled()

    fireEvent.change(input, { target: { files: [new File(['a'], '.env')] } })
    expect(screen.getByRole('alert')).toHaveTextContent('Nothing to preview')
    expect(submit()).toBeDisabled()
  })

  it('lets only a one service app pick how the folder is built', () => {
    open(true)
    expect(screen.getByLabelText('Preview name')).toBeInTheDocument()
    expect(screen.queryByLabelText('How to build it')).toBeNull()
  })
})

describe('NewPreviewDialog images', () => {
  async function openImages() {
    const onClose = open()
    await userEvent.click(screen.getByRole('radio', { name: 'Images from CI' }))
    return onClose
  }

  it('sends one image for a one service app', async () => {
    serve({ build_type: 'dockerfile', preview_enabled: true })
    const onClose = await openImages()
    await userEvent.type(await screen.findByLabelText('Image'), 'org/web:42')
    expect(submit()).toBeDisabled()
    await userEvent.type(screen.getByLabelText('Pull request number'), '42')
    await userEvent.click(submit())
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(posted()).toEqual({
      url: '/api/v1/apps/web/previews',
      body: { pr_number: 42, image: 'org/web:42' },
    })
  })

  it('needs an image for every built service', async () => {
    serve({
      preview_enabled: true,
      services: {
        api: { build: { type: 'dockerfile' } },
        site: { build: { type: 'dockerfile' } },
        docs: { build: { type: 'dockerfile' } },
        cache: { build: { type: 'image' } },
      },
    })
    const onClose = await openImages()
    await userEvent.type(await screen.findByLabelText('api'), 'org/api:7')
    await userEvent.type(screen.getByLabelText('Pull request number'), '7')
    expect(submit()).toBeDisabled()
    expect(screen.queryByLabelText('docs')).toBeNull()
    expect(screen.queryByLabelText('cache')).toBeNull()
    await userEvent.type(screen.getByLabelText('site'), 'org/site:7')
    await userEvent.click(submit())
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(posted()?.body).toEqual({
      pr_number: 7,
      images: { api: 'org/api:7', site: 'org/site:7' },
    })
  })

  it.each([
    ['no repository', null, /Images need a connected repository/],
    [
      'previews turned off',
      { build_type: 'dockerfile' as const, preview_enabled: false },
      /Turn on pull request previews/,
    ],
    [
      'a static site',
      { build_type: 'static' as const, preview_enabled: true },
      /A static site has no image/,
    ],
  ])('says why images cannot be used with %s', async (_, source, message) => {
    serve(source)
    await openImages()
    expect(await screen.findByText(message)).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'Start preview' })).toBeNull()
  })
})

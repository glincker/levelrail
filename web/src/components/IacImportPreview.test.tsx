import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import commonEn from '../locales/en/common.json'
import settingsEn from '../locales/en/settings.json'
import settingsIacEn from '../locales/en/settingsIac.json'
import { IacImportPreview } from './IacImportPreview'
import { oversizedFile, unreadableFile } from '../test/badFiles'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['settings'],
  defaultNS: 'settings',
  resources: {
    en: { common: commonEn, settings: settingsEn, settingsIac: settingsIacEn },
  },
  interpolation: { escapeValue: false },
})

function setup() {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <IacImportPreview name="web" />
    </QueryClientProvider>,
  )
}

async function openAndPreview() {
  await userEvent.click(screen.getByRole('button', { name: /import yaml/i }))
  await userEvent.type(screen.getByLabelText(/yaml to preview/i), 'kind: App')
  await userEvent.click(screen.getByRole('button', { name: /^preview$/i }))
}

describe('IacImportPreview', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('plans the pasted YAML, then applies that exact plan', async () => {
    const plan = {
      changes: [{ kind: 'App', name: 'web', action: 'create' }],
      summary: { create: 1, update: 0, delete: 0, noop: 0, error: 0 },
      hash: 'h',
    }
    const result = { plan, results: [], applied: 1, failed: 0, skipped: 0 }
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >((url) =>
      Promise.resolve(
        new Response(
          JSON.stringify(url.endsWith('/plan') ? { plan } : { result }),
          { status: 200 },
        ),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    setup()
    await openAndPreview()
    await waitFor(() => expect(screen.getByText('App/web')).toBeTruthy())
    expect(String(fetchMock.mock.calls[0]?.[0])).toContain('/apply/plan')
    expect(screen.getByText(/lrail apply -f/)).toBeTruthy()
    await userEvent.click(screen.getByRole('button', { name: /^apply$/i }))
    await waitFor(() => expect(screen.getByText(/applied 1/i)).toBeTruthy())
    expect(fetchMock.mock.calls[1]?.[1]?.body as string).toContain(
      '"expected_plan_hash":"h"',
    )
  })

  it('keeps the text and says why when a file cannot be read', async () => {
    setup()
    await userEvent.click(screen.getByRole('button', { name: /import yaml/i }))
    const box = screen.getByLabelText(/yaml to preview/i)
    await userEvent.type(box, 'kind: App')
    const input = screen.getByLabelText(settingsIacEn.iacImport.uploadLabel)
    for (const [file, message] of [
      [oversizedFile('big.yaml'), 'big.yaml is too large to read here.'],
      [unreadableFile('gone.yaml'), 'gone.yaml could not be read.'],
    ] as const) {
      fireEvent.change(input, { target: { files: [file] } })
      await screen.findByText(message)
      expect(box).toHaveValue('kind: App')
    }
  })

  it('renders plan errors inline', async () => {
    vi.stubGlobal(
      'fetch',
      vi
        .fn()
        .mockResolvedValue(
          new Response(JSON.stringify({ error: 'bad yaml' }), { status: 400 }),
        ),
    )
    setup()
    await openAndPreview()
    await waitFor(() => expect(screen.getByRole('alert')).toBeTruthy())
  })

  function stubPlan(name: string, errors = 0, applyStatus = 200, code = '') {
    const plan = {
      changes: [{ kind: 'App', name, action: 'update' }],
      summary: { create: 0, update: 1, delete: 0, noop: 0, error: errors },
      hash: 'h',
    }
    const result = { plan, results: [], applied: 1, failed: 0, skipped: 0 }
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >((url) => {
      if (url.endsWith('/plan'))
        return Promise.resolve(new Response(JSON.stringify({ plan })))
      return Promise.resolve(
        new Response(
          JSON.stringify(
            applyStatus === 200 ? { result } : { error: 'refused', code },
          ),
          { status: applyStatus },
        ),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    return fetchMock
  }

  const clickApply = () =>
    userEvent.click(screen.getByRole('button', { name: /^apply$/i }))

  it('asks before changing another resource', async () => {
    const fetchMock = stubPlan('b')
    setup()
    await openAndPreview()
    await screen.findByText('App/b')
    await clickApply()
    expect(fetchMock).toHaveBeenCalledTimes(1)
    await userEvent.click(
      screen.getByRole('button', { name: /apply all changes/i }),
    )
    await waitFor(() => expect(fetchMock).toHaveBeenCalledTimes(2))
  })

  it('offers Preview again after a stale plan', async () => {
    stubPlan('web', 0, 409, 'plan_stale')
    setup()
    await openAndPreview()
    await screen.findByText('App/web')
    await clickApply()
    expect(
      await screen.findByRole('button', { name: /preview again/i }),
    ).toBeTruthy()
  })

  it('explains that apply is switched off', async () => {
    stubPlan('web', 0, 503, 'apply_disabled')
    setup()
    await openAndPreview()
    await screen.findByText('App/web')
    await clickApply()
    expect(await screen.findByText(/switched off/i)).toBeTruthy()
    expect(screen.queryByRole('button', { name: /^apply$/i })).toBeNull()
  })

  it('offers no Apply for a plan without a hash', async () => {
    const plan = {
      changes: [{ kind: 'App', name: 'web', action: 'update' }],
      summary: { create: 0, update: 1, delete: 0, noop: 0, error: 0 },
    }
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response(JSON.stringify({ plan })))),
    )
    setup()
    await openAndPreview()
    await screen.findByText('App/web')
    expect(screen.queryByRole('button', { name: /^apply$/i })).toBeNull()
  })

  it('offers no Apply when the plan has errors', async () => {
    stubPlan('web', 1)
    setup()
    await openAndPreview()
    await screen.findByText('App/web')
    expect(screen.queryByRole('button', { name: /^apply$/i })).toBeNull()
  })
})

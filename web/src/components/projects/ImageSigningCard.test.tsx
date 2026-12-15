import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ImageSigningCard } from './ImageSigningCard'
import signingEn from '../../locales/en/projectImageSigning.json'
import { createTestQueryClient } from '@/test/testQueryClient'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['projectImageSigning'],
  defaultNS: 'projectImageSigning',
  resources: { en: { projectImageSigning: signingEn } },
  interpolation: { escapeValue: false },
})

function jsonRes(body: unknown, status = 200): Response {
  return {
    ok: status >= 200 && status < 300,
    status,
    headers: new Headers(),
    json: () => Promise.resolve(body),
  } as unknown as Response
}

function renderCard() {
  return render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <ImageSigningCard projectId="p1" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

function stub(
  policy: object,
  calls: { url: string; method: string; body?: string }[],
  verify: object = {},
) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const method = init?.method ?? 'GET'
      calls.push({ url, method, body: init?.body as string | undefined })
      if (url.endsWith('/verify')) return Promise.resolve(jsonRes(verify))
      return Promise.resolve(jsonRes(policy))
    }),
  )
}

const base = {
  project_id: 'p1',
  mode: '',
  effective_mode: 'off',
  keys: [],
}

describe('ImageSigningCard', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('shows the instance default chip and PUTs a changed mode', async () => {
    const calls: { url: string; method: string; body?: string }[] = []
    stub(base, calls)
    renderCard()
    expect(await screen.findByText('Off (instance default)')).toBeTruthy()

    const user = userEvent.setup()
    await user.click(screen.getByLabelText('Warn'))
    await user.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() =>
      expect(calls.some((c) => c.method === 'PUT')).toBe(true),
    )
    const put = calls.find((c) => c.method === 'PUT')
    expect(JSON.parse(put?.body ?? '{}')).toEqual({ mode: 'warn', keys: [] })
  })

  it('blocks enforce with no keys', async () => {
    const calls: { url: string; method: string; body?: string }[] = []
    stub(base, calls)
    renderCard()
    await screen.findByText('Off (instance default)')
    const user = userEvent.setup()
    await user.click(screen.getByLabelText('Enforce'))
    expect(screen.getByText(/would block every deploy/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Save' })).toHaveProperty(
      'disabled',
      true,
    )
  })

  it('renders verified and failed check results', async () => {
    const calls: { url: string; method: string; body?: string }[] = []
    stub(base, calls, {
      image: 'a:1',
      digest: 'sha256:x',
      verified: false,
      reason: 'bad_signature',
    })
    renderCard()
    await screen.findByText('Off (instance default)')
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Check an image'), 'a:1')
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    expect(
      await screen.findByText(/does not match any trusted key/),
    ).toBeTruthy()
    const post = calls.find((c) => c.url.endsWith('/verify'))
    expect(JSON.parse(post?.body ?? '{}')).toEqual({ image: 'a:1' })
  })

  it('renders a verified check with the matching key', async () => {
    stub(base, [], {
      image: 'a:1',
      digest: 'sha256:x',
      verified: true,
      key_fingerprint: 'SHA256:abcdefghijklmnopqrstuvwxyz',
    })
    renderCard()
    await screen.findByText('Off (instance default)')
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Check an image'), 'a:1')
    await user.click(screen.getByRole('button', { name: 'Verify' }))
    const status = await screen.findByRole('status')
    expect(status.textContent).toContain('Signature verified with key')
    expect(status.textContent).toContain('SHA256:abcdefghijkl')
  })

  it('adds a pasted key, drops a stored one and PUTs the new list', async () => {
    const calls: { url: string; method: string; body?: string }[] = []
    const stored = 'stored-pem'
    stub(
      {
        ...base,
        mode: 'enforce',
        effective_mode: 'enforce',
        keys: [{ fingerprint: 'SHA256:old', pem: stored }],
      },
      calls,
    )
    renderCard()
    await screen.findByText('SHA256:old')
    const user = userEvent.setup()
    const box = screen.getByLabelText('Add public key')

    await user.type(box, 'not a key')
    expect(screen.getByRole('button', { name: 'Add key' })).toHaveProperty(
      'disabled',
      true,
    )
    await user.clear(box)
    const pem = '-----BEGIN PUBLIC KEY-----\nAAAA\n-----END PUBLIC KEY-----'
    await user.type(box, pem)
    await user.click(screen.getByRole('button', { name: 'Add key' }))
    await user.click(
      screen.getByRole('button', { name: 'Remove key SHA256:old' }),
    )
    await user.click(screen.getByRole('button', { name: 'Save' }))

    await waitFor(() =>
      expect(calls.some((c) => c.method === 'PUT')).toBe(true),
    )
    const put = calls.find((c) => c.method === 'PUT')
    expect(JSON.parse(put?.body ?? '{}')).toEqual({
      mode: 'enforce',
      keys: [pem],
    })
  })
})

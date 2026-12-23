import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import extensionsEn from '../../locales/en/extensions.json'
import { PluginCredentialForm } from './PluginCredentialForm'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['extensions', 'common'],
  defaultNS: 'extensions',
  resources: { en: { extensions: extensionsEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

const FIELDS = [
  {
    name: 'key',
    label: 'Access key',
    secret: false,
    required: true,
    placeholder: '',
  },
  {
    name: 'secret',
    label: 'Secret key',
    secret: true,
    required: true,
    placeholder: '',
  },
  {
    name: 'org',
    label: 'Organization ID',
    secret: false,
    required: false,
    placeholder: '',
  },
]

function wrap() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <PluginCredentialForm
        provider="scaleway"
        fields={FIELDS}
        onSaved={() => {}}
      />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response('[]'))),
  )
})
afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('PluginCredentialForm', () => {
  it('marks optional fields and keeps Save disabled until required ones are filled', () => {
    wrap()
    expect(screen.getAllByText('optional')).toHaveLength(1)
    const save = screen.getByRole('button', { name: 'Save and connect' })
    expect((save as HTMLButtonElement).disabled).toBe(true)
    expect(save.getAttribute('title')).toMatch(/required fields/i)
    fireEvent.change(screen.getByLabelText(/Access key/), {
      target: { value: 'a' },
    })
    fireEvent.change(screen.getByLabelText(/Secret key/), {
      target: { value: 'b' },
    })
    expect((save as HTMLButtonElement).disabled).toBe(false)
  })

  it('masks the secret and toggles it with the show button', () => {
    wrap()
    const secret = screen.getByLabelText(/Secret key/)
    expect(secret.getAttribute('type')).toBe('password')
    expect(secret.getAttribute('spellcheck')).toBe('false')
    fireEvent.click(screen.getByRole('button', { name: /show/i }))
    expect(secret.getAttribute('type')).toBe('text')
  })
})

describe('PluginCredentialForm credential modes', () => {
  const entry = {
    id: 'aliyun',
    credentialModes: [
      {
        id: 'ram-user',
        label: 'RAM user key',
        summary: '',
        recommended: true,
        docsUrl: '',
        fields: [FIELDS[0]],
      },
      {
        id: 'sts-role',
        label: 'STS role',
        summary: '',
        recommended: false,
        docsUrl: '',
        fields: [FIELDS[2]],
      },
    ],
  } as unknown as Parameters<typeof PluginCredentialForm>[0]['entry']

  it('switches fields per mode and posts the chosen mode', async () => {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false } },
    })
    const fetchMock = vi.fn(() => Promise.resolve(new Response('{}')))
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={qc}>
        <PluginCredentialForm
          provider="aliyun"
          entry={entry}
          fields={[]}
          showHeader={false}
          onSaved={() => {}}
        />
      </QueryClientProvider>,
    )
    expect(screen.getByLabelText(/Access key/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: /STS role/ }))
    expect(screen.queryByLabelText(/Access key/)).toBeNull()
    fireEvent.click(screen.getByRole('button', { name: /Save and connect/ }))
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalled())
    const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
    expect(JSON.parse(calls[0]?.[1].body as string)).toMatchObject({
      mode: 'sts-role',
    })
  })

  it('hides the switch for a single implicit mode', () => {
    wrap()
    expect(screen.queryByRole('group', { name: /credential type/i })).toBeNull()
  })
})

const OLD_ALIBABA = [
  {
    name: 'access_key_secret',
    label: 'Access key secret',
    secret: true,
    required: true,
    placeholder: '',
  },
  {
    name: 'access_key_id',
    label: 'Access key ID',
    secret: false,
    required: true,
    placeholder: '',
  },
  {
    name: 'region_default',
    label: 'Default region',
    secret: false,
    required: false,
    placeholder: '',
  },
  {
    name: 'role_arn',
    label: 'RAM role ARN (optional)',
    secret: false,
    required: false,
    placeholder: '',
  },
]

function mount(
  fields: typeof OLD_ALIBABA,
  fetchMock: ReturnType<typeof vi.fn>,
) {
  vi.stubGlobal('fetch', fetchMock)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <PluginCredentialForm
        provider="alibaba"
        fields={fields}
        showHeader={false}
        onSaved={() => {}}
        onCancel={() => {}}
      />
    </QueryClientProvider>,
  )
}

describe('PluginCredentialForm footer and test flow', () => {
  it('enables Save and Test for the old credential_fields shape and sends trimmed values with verify', async () => {
    const fetchMock = vi.fn(() => Promise.resolve(new Response('{}')))
    mount(OLD_ALIBABA, fetchMock)
    const save = screen.getByRole<HTMLButtonElement>('button', {
      name: 'Save and connect',
    })
    const test = screen.getByRole<HTMLButtonElement>('button', {
      name: 'Test connection',
    })
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeTruthy()
    expect(save.disabled && test.disabled).toBe(true)
    fireEvent.change(screen.getByLabelText(/Access key secret/), {
      target: { value: ' fake-secret-value ' },
    })
    fireEvent.change(screen.getByLabelText(/Access key ID/), {
      target: { value: 'LTAIfake0000' },
    })
    expect(save.disabled).toBe(false)
    expect(test.disabled).toBe(false)
    fireEvent.click(save)
    await vi.waitFor(() => expect(fetchMock).toHaveBeenCalled())
    const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
    expect(calls[0]?.[0]).toBe('/api/v1/node-providers')
    expect(JSON.parse(calls[0]?.[1].body as string)).toMatchObject({
      provider: 'alibaba',
      verify: true,
      credentials: {
        access_key_secret: 'fake-secret-value',
        access_key_id: 'LTAIfake0000',
      },
    })
  })

  it('tests without saving and shows who is connected', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            ok: true,
            message: 'Connected: RAM user levelrail-app, account ending 1898',
          }),
        ),
      ),
    )
    mount(OLD_ALIBABA, fetchMock)
    fireEvent.change(screen.getByLabelText(/Access key secret/), {
      target: { value: 'fake-secret-value' },
    })
    fireEvent.change(screen.getByLabelText(/Access key ID/), {
      target: { value: 'LTAIfake0000' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Test connection' }))
    expect(
      await screen.findByText(/Connected as RAM user levelrail-app/),
    ).toBeTruthy()
    const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
    expect(calls[0]?.[0]).toBe('/api/v1/node-providers/alibaba/test')
  })

  it('keeps values and shows one fix hint after a failed test', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({
            ok: false,
            message:
              'The provider refused the credential: main account key not allowed',
          }),
        ),
      ),
    )
    mount(OLD_ALIBABA, fetchMock)
    fireEvent.change(screen.getByLabelText(/Access key secret/), {
      target: { value: 'fake-secret-value' },
    })
    fireEvent.change(screen.getByLabelText(/Access key ID/), {
      target: { value: 'LTAIfake0000' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Test connection' }))
    expect(await screen.findByText(/Create a RAM user/)).toBeTruthy()
    expect(screen.getByLabelText<HTMLInputElement>(/Access key ID/).value).toBe(
      'LTAIfake0000',
    )
  })

  it('warns about spaces inside a pasted value', () => {
    mount(OLD_ALIBABA, vi.fn())
    fireEvent.change(screen.getByLabelText(/Access key ID/), {
      target: { value: 'LTAI fake' },
    })
    expect(screen.getByText(/Contains spaces/)).toBeTruthy()
  })
})

describe('PluginCredentialForm test always ends', () => {
  function fill() {
    fireEvent.change(screen.getByLabelText(/Access key secret/), {
      target: { value: 'fake-secret-value' },
    })
    fireEvent.change(screen.getByLabelText(/Access key ID/), {
      target: { value: 'LTAIfake0000' },
    })
  }
  const testBtn = () =>
    screen.getByRole('button', { name: /Test connection|Testing/ })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('sends only the filled keys for the test', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(JSON.stringify({ ok: false, message: 'nope' })),
      ),
    )
    mount(OLD_ALIBABA, fetchMock)
    fill()
    fireEvent.click(testBtn())
    await screen.findByText('nope')
    const calls = fetchMock.mock.calls as unknown as [string, RequestInit][]
    const body = JSON.parse(calls[0]?.[1].body as string) as {
      credentials: Record<string, string>
    }
    expect(Object.keys(body.credentials).sort()).toEqual([
      'access_key_id',
      'access_key_secret',
    ])
  })

  it('shows the 400 text with the plugin hint and a retry, and re-enables the buttons', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        new Response(
          JSON.stringify({ error: 'unknown credential field default_region' }),
          {
            status: 400,
          },
        ),
      ),
    )
    mount(OLD_ALIBABA, fetchMock)
    fill()
    fireEvent.click(testBtn())
    expect(await screen.findByText(/unknown credential field/)).toBeTruthy()
    expect(screen.getByText(/does not accept that field/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy()
    expect((testBtn() as HTMLButtonElement).disabled).toBe(false)
    expect(
      screen.getByRole<HTMLButtonElement>('button', {
        name: 'Save and connect',
      }).disabled,
    ).toBe(false)
  })

  it('ends in a red result on a network error', async () => {
    mount(
      OLD_ALIBABA,
      vi.fn(() => Promise.reject(new Error('Failed to fetch'))),
    )
    fill()
    fireEvent.click(testBtn())
    expect(await screen.findByText('Failed to fetch')).toBeTruthy()
  })

  it('ends in a red result on an unreadable 200 answer', async () => {
    mount(
      OLD_ALIBABA,
      vi.fn(() => Promise.resolve(new Response('not json'))),
    )
    fill()
    fireEvent.click(testBtn())
    expect(await screen.findByText(/unreadable answer/)).toBeTruthy()
  })

  it('shows live progress, then gives up at the timeout', async () => {
    vi.useFakeTimers()
    const hang = vi.fn(
      (_u: string, init: RequestInit) =>
        new Promise<Response>((_res, rej) => {
          init.signal?.addEventListener('abort', () =>
            rej(new DOMException('aborted', 'AbortError')),
          )
        }),
    )
    mount(OLD_ALIBABA, hang)
    fill()
    fireEvent.click(testBtn())
    expect(screen.getByText(/Contacting/)).toBeTruthy()
    await vi.advanceTimersByTimeAsync(7000)
    expect(
      screen.getByText(/Still waiting for .*Gives up after 30s/),
    ).toBeTruthy()
    expect(screen.getByText('7s')).toBeTruthy()
    await vi.advanceTimersByTimeAsync(24000)
    expect(screen.getByText(/got no answer in time/)).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Retry' })).toBeTruthy()
  })

  it('aborts a running test when the modal unmounts', async () => {
    let signal: AbortSignal | undefined
    const hang = vi.fn((_u: string, init: RequestInit) => {
      signal = init.signal ?? undefined
      return new Promise<Response>(() => {})
    })
    const view = mount(OLD_ALIBABA, hang)
    fill()
    fireEvent.click(testBtn())
    await vi.waitFor(() => expect(signal).toBeDefined())
    expect(signal?.aborted).toBe(false)
    view.unmount()
    expect(signal?.aborted).toBe(true)
  })

  it('aborts and clears the test when a value changes', async () => {
    let signal: AbortSignal | undefined
    const hang = vi.fn((_u: string, init: RequestInit) => {
      signal = init.signal ?? undefined
      return new Promise<Response>(() => {})
    })
    mount(OLD_ALIBABA, hang)
    fill()
    fireEvent.click(testBtn())
    await vi.waitFor(() => expect(signal).toBeDefined())
    fireEvent.change(screen.getByLabelText(/Access key ID/), {
      target: { value: 'LTAIother' },
    })
    expect(signal?.aborted).toBe(true)
    expect(screen.queryByText(/Contacting/)).toBeNull()
  })
})

import type { ReactNode } from 'react'
import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import clustersEn from '../../locales/en/clusters.json'
import commonEn from '../../locales/en/common.json'
import { ConnectClusterForm } from './ConnectClusterForm'
import { oversizedFile, unreadableFile } from '../../test/badFiles'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="/x">{children}</a>,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'clusters'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, clusters: clustersEn } },
  interpolation: { escapeValue: false },
})

const PRIVATE = 'PRIVATE-KEY-MATERIAL-XYZ'
const KEY = JSON.stringify({
  type: 'service_account',
  client_email: 'lr@demo-proj.iam.gserviceaccount.com',
  private_key: PRIVATE,
})

function stub(status: number, body: unknown) {
  const fn = vi.fn((url: string, init?: RequestInit) => {
    void url
    void init
    return Promise.resolve(
      new Response(JSON.stringify(body), {
        status,
        headers: { 'Content-Type': 'application/json' },
      }),
    )
  })
  vi.stubGlobal('fetch', fn)
  return fn
}

function renderForm() {
  const client = createTestQueryClient()
  render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={i18n}>
        <ConnectClusterForm existing={[]} />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return client
}

async function fill(user: ReturnType<typeof userEvent.setup>) {
  await user.click(screen.getByRole('radio', { name: 'Google GKE' }))
  await user.type(screen.getByLabelText('API server URL'), 'https://34.1.2.3')
  await user.type(screen.getByLabelText('CA certificate'), 'PEM')
  fireEvent.change(screen.getByLabelText('Service account key (JSON)'), {
    target: { value: KEY },
  })
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('GkeConnectForm', () => {
  it('keeps the CA field and says why a file was not loaded', async () => {
    const user = userEvent.setup()
    renderForm()
    await user.click(screen.getByRole('radio', { name: 'Google GKE' }))
    await user.type(screen.getByLabelText('CA certificate'), 'PEM')
    const input = screen.getByLabelText('CA certificate file')
    for (const [file, message] of [
      [oversizedFile('big.crt'), 'big.crt is too large to read here.'],
      [unreadableFile('gone.crt'), 'gone.crt could not be read.'],
    ] as const) {
      fireEvent.change(input, { target: { files: [file] } })
      await screen.findByText(message)
      expect(screen.getByLabelText('CA certificate')).toHaveValue('PEM')
    }
    fireEvent.change(screen.getByLabelText('Service account key file'), {
      target: { files: [unreadableFile('sa.json')] },
    })
    await screen.findByText('sa.json could not be read.')
    expect(screen.getByLabelText('Service account key (JSON)')).toHaveValue('')
  })

  it('validates the host and the key without showing the private key', async () => {
    const user = userEvent.setup()
    renderForm()
    await user.click(screen.getByRole('radio', { name: 'Google GKE' }))
    expect(screen.getByText('Beta')).toBeInTheDocument()
    await user.type(screen.getByLabelText('API server URL'), 'https://x.test')
    expect(screen.getByText(/is not an IP address/)).toBeVisible()
    fireEvent.change(screen.getByLabelText('Service account key (JSON)'), {
      target: { value: '{"type":"user"}' },
    })
    expect(screen.getByText(/not a service account key/)).toBeVisible()
    fireEvent.change(screen.getByLabelText('Service account key (JSON)'), {
      target: { value: KEY },
    })
    expect(
      screen.getByText(
        'Key for lr@demo-proj.iam.gserviceaccount.com is ready.',
      ),
    ).toBeVisible()
    expect(screen.getByLabelText('Name')).toHaveValue('demo-proj')
    expect(screen.queryByText(PRIVATE)).toBeNull()
    expect(
      screen.getByRole('button', { name: 'Connect Google GKE' }),
    ).toBeDisabled()
  })

  it('sends the gke payload and clears the key afterwards', async () => {
    const fetchMock = stub(201, { name: 'demo-proj' })
    const user = userEvent.setup()
    const client = renderForm()
    await fill(user)
    await user.click(screen.getByRole('button', { name: 'Connect Google GKE' }))

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    const [url, init] = fetchMock.mock.calls[0] ?? []
    expect(String(url)).not.toContain(PRIVATE)
    const sent = JSON.parse(
      typeof init?.body === 'string' ? init.body : '{}',
    ) as Record<string, unknown>
    expect(sent).toMatchObject({
      auth: 'gcp_gke',
      gke: { service_account_key: KEY },
    })
    expect(screen.getByLabelText('Service account key (JSON)')).toHaveValue('')
    await waitFor(() => {
      expect(client.getMutationCache().getAll()).toHaveLength(0)
    })
    expect(
      JSON.stringify(
        client
          .getQueryCache()
          .getAll()
          .map((q) => q.queryKey),
      ),
    ).not.toContain(PRIVATE)
  })

  it('explains k8s_gke_disabled with a link to settings', async () => {
    stub(403, { error: 'gke off', code: 'k8s_gke_disabled' })
    const user = userEvent.setup()
    renderForm()
    await fill(user)
    await user.click(screen.getByRole('button', { name: 'Connect Google GKE' }))
    expect(await screen.findByText('Google GKE is turned off.')).toBeVisible()
    expect(
      screen.getByRole('link', { name: 'Open Runtime settings' }),
    ).toHaveAttribute('href', '/settings/security-runtime')
  })

  it('shows the permissions note and the host refusal message', async () => {
    stub(400, {
      error:
        'the server host must end in gke.goog or be an IP address; the runtime setting k8s.gke_any_server_host lifts this',
    })
    const user = userEvent.setup()
    renderForm()
    await fill(user)
    await user.click(screen.getByText('What permissions do I need?'))
    expect(screen.getByText(/roles\/container\.clusterViewer/)).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Connect Google GKE' }))
    expect(
      await screen.findByText(/Levelrail refused this server host/),
    ).toBeVisible()
  })
})

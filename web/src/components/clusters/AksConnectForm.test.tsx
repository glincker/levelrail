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

const SECRET = 'AZURE-CLIENT-SECRET-XYZ'
const TENANT = '11111111-2222-3333-4444-555555555555'
const CLIENT = 'aaaaaaaa-bbbb-cccc-dddd-eeeeeeeeeeee'
const SERVER = 'https://prod-dns-1a2b3c.hcp.westeurope.azmk8s.io:443'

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
  await user.click(screen.getByRole('radio', { name: 'Azure AKS' }))
  await user.type(screen.getByLabelText('API server URL'), SERVER)
  await user.type(screen.getByLabelText('CA certificate'), 'PEM')
  await user.type(screen.getByLabelText('Tenant ID'), TENANT)
  await user.type(screen.getByLabelText('Client ID'), CLIENT)
  await user.type(screen.getByLabelText('Client secret'), SECRET)
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AksConnectForm', () => {
  it('keeps the CA field and says why a file was not loaded', async () => {
    const user = userEvent.setup()
    renderForm()
    await user.click(screen.getByRole('radio', { name: 'Azure AKS' }))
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
  })

  it('validates the host and ids before anything is sent', async () => {
    const user = userEvent.setup()
    renderForm()
    await user.click(screen.getByRole('radio', { name: 'Azure AKS' }))
    expect(screen.getByText('Beta')).toBeInTheDocument()
    await user.type(screen.getByLabelText('API server URL'), 'https://x.test')
    expect(screen.getByText(/does not end in \.azmk8s\.io/)).toBeVisible()
    await user.type(screen.getByLabelText('Tenant ID'), 'not a tenant')
    expect(screen.getByText(/tenant GUID or a verified domain/)).toBeVisible()
    await user.type(screen.getByLabelText('Client ID'), 'abc')
    expect(screen.getByText(/application \(client\) ID GUID/)).toBeVisible()
    expect(
      screen.getByRole('button', { name: 'Connect Azure AKS' }),
    ).toBeDisabled()
  })

  it('sends the aks payload and clears the secret afterwards', async () => {
    const fetchMock = stub(201, { name: 'prod-dns-1a2b3c' })
    const user = userEvent.setup()
    const client = renderForm()
    await fill(user)
    expect(screen.getByLabelText('Name')).toHaveValue('prod-dns-1a2b3c')
    await user.click(screen.getByRole('button', { name: 'Connect Azure AKS' }))

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    const [url, init] = fetchMock.mock.calls[0] ?? []
    expect(String(url)).not.toContain(SECRET)
    const sent = JSON.parse(
      typeof init?.body === 'string' ? init.body : '{}',
    ) as Record<string, unknown>
    expect(sent).toMatchObject({
      name: 'prod-dns-1a2b3c',
      server: SERVER,
      ca: 'PEM',
      auth: 'azure_aks',
      aks: { tenant_id: TENANT, client_id: CLIENT, client_secret: SECRET },
    })
    expect(screen.getByLabelText('Client secret')).toHaveValue('')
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
    ).not.toContain(SECRET)
  })

  it('explains k8s_aks_disabled with a link to settings', async () => {
    stub(403, { error: 'aks off', code: 'k8s_aks_disabled' })
    const user = userEvent.setup()
    renderForm()
    await fill(user)
    await user.click(screen.getByRole('button', { name: 'Connect Azure AKS' }))
    expect(await screen.findByText('Azure AKS is turned off.')).toBeVisible()
    expect(
      screen.getByRole('link', { name: 'Open Runtime settings' }),
    ).toHaveAttribute('href', '/settings/security-runtime')
    expect(screen.getByLabelText('Client secret')).toHaveValue('')
  })

  it('shows the permissions note and the host refusal message', async () => {
    stub(400, {
      error:
        'the server host must end in azmk8s.io, azmk8s.us or chinacloudapi.cn; the runtime setting k8s.aks_any_server_host lifts this',
    })
    const user = userEvent.setup()
    renderForm()
    await fill(user)
    await user.click(screen.getByText('What permissions do I need?'))
    expect(screen.getByText(/Microsoft Entra ID integration/)).toBeVisible()
    expect(
      screen.getByText(/Azure Kubernetes Service RBAC Cluster User/),
    ).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Connect Azure AKS' }))
    expect(
      await screen.findByText(/Levelrail refused this server host/),
    ).toBeVisible()
  })
})

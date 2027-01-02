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

const SECRET = 'wJalrXUtnFEMI/K7MDENG/bPxRfiCYEXAMPLEKEY'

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
  await user.click(screen.getByRole('radio', { name: 'Amazon EKS' }))
  await user.type(screen.getByLabelText('AWS region'), 'eu-west-1')
  await user.type(screen.getByLabelText('EKS cluster name'), 'prod')
  await user.type(
    screen.getByLabelText('API server URL'),
    'https://ABC.gr7.eu-west-1.eks.amazonaws.com',
  )
  await user.type(screen.getByLabelText('CA certificate'), 'PEM')
  await user.type(screen.getByLabelText('Access key ID'), 'AKIAEXAMPLEKEYID1')
  await user.type(screen.getByLabelText('Secret access key'), SECRET)
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('EksConnectForm', () => {
  it('keeps the CA field and says why a file was not loaded', async () => {
    const user = userEvent.setup()
    renderForm()
    await user.click(screen.getByRole('radio', { name: 'Amazon EKS' }))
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

  it('validates fields and warns about a foreign server host', async () => {
    const user = userEvent.setup()
    renderForm()
    await user.click(screen.getByRole('radio', { name: 'Amazon EKS' }))
    expect(screen.getByText('Beta')).toBeInTheDocument()
    await user.type(screen.getByLabelText('AWS region'), 'nope')
    expect(screen.getByText(/Use a region like/)).toBeInTheDocument()
    await user.type(screen.getByLabelText('API server URL'), 'https://x.test')
    expect(screen.getByText(/does not end in/)).toBeVisible()
    await user.type(screen.getByLabelText('Access key ID'), 'abc')
    expect(screen.getByText(/capital letters/)).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'Connect Amazon EKS' }),
    ).toBeDisabled()
  })

  it('sends the eks payload and clears the secrets afterwards', async () => {
    const fetchMock = stub(201, { name: 'prod' })
    const user = userEvent.setup()
    const client = renderForm()
    await fill(user)
    await user.click(screen.getByRole('button', { name: 'Connect Amazon EKS' }))

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    const [url, init] = fetchMock.mock.calls[0] ?? []
    expect(String(url)).not.toContain(SECRET)
    const sent = JSON.parse(
      typeof init?.body === 'string' ? init.body : '{}',
    ) as Record<string, unknown>
    expect(sent).toMatchObject({
      auth: 'aws_eks',
      eks: {
        region: 'eu-west-1',
        cluster_name: 'prod',
        secret_access_key: SECRET,
      },
    })
    expect(screen.getByLabelText('Secret access key')).toHaveValue('')
    expect(screen.getByLabelText('Access key ID')).toHaveValue('')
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

  it('explains k8s_eks_disabled with a link to settings', async () => {
    stub(403, { error: 'eks off', code: 'k8s_eks_disabled' })
    const user = userEvent.setup()
    renderForm()
    await fill(user)
    await user.click(screen.getByRole('button', { name: 'Connect Amazon EKS' }))
    expect(await screen.findByText('Amazon EKS is turned off.')).toBeVisible()
    expect(
      screen.getByRole('link', { name: 'Open Runtime settings' }),
    ).toHaveAttribute('href', '/settings/security-runtime')
  })

  it('shows the IAM note and the host refusal message', async () => {
    stub(400, {
      error:
        'the server host must end in eks.amazonaws.com or eks.amazonaws.com.cn; x',
    })
    const user = userEvent.setup()
    renderForm()
    await fill(user)
    await user.click(screen.getByText('What IAM permissions do I need?'))
    expect(screen.getByText(/EKS access entry/)).toBeVisible()
    await user.click(screen.getByRole('button', { name: 'Connect Amazon EKS' }))
    expect(
      await screen.findByText(/Levelrail refused this server host/),
    ).toBeVisible()
  })
})

import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { InternalCaTrustDialog } from './InternalCaTrustDialog'

const CA = {
  pem: 'PEM',
  fingerprint_sha256: 'AA:BB',
  subject: 'CN=Lab',
  not_after: '2036-01-01T00:00:00Z',
  hosts: null,
}

function stubLink(status: number, body: object) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve(new Response(JSON.stringify(body), { status })),
    ),
  )
}

function mount(device: string) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <AllI18n>
        <InternalCaTrustDialog ca={CA} open onOpenChange={() => undefined} />
      </AllI18n>
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByRole('radio', { name: device }))
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('InternalCaTrustDialog', () => {
  it('gives an iPhone the profile link on an address it can reach', async () => {
    stubLink(200, {
      profile_path: '/hook/ca.mobileconfig',
      certificate_path: '/hook/ca.cer',
      dashboard_url: 'https://dash.example.com',
      expires_at: new Date(Date.now() + 900_000).toISOString(),
    })
    mount('iPhone, iPad')
    expect(
      await screen.findByText('https://dash.example.com/hook/ca.mobileconfig'),
    ).toBeTruthy()
    expect(screen.getByText('AA:BB')).toBeTruthy()
    expect(screen.getByText(/More Details/)).toBeTruthy()
    expect(screen.queryByText(/plain HTTP/)).toBeNull()
  })

  it('warns when the phone link is plain HTTP', async () => {
    stubLink(200, {
      profile_path: '/hook/ca.mobileconfig',
      certificate_path: '/hook/ca.cer',
      dashboard_url: 'http://192.168.1.5:8080',
      expires_at: new Date(Date.now() + 900_000).toISOString(),
    })
    mount('iPhone, iPad')
    expect(await screen.findByText(/plain HTTP/)).toBeTruthy()
  })

  it('keeps the download when no phone link can be made', async () => {
    stubLink(503, { error: 'phone links need the master key' })
    mount('Android')
    expect(await screen.findByText('Could not make a phone link')).toBeTruthy()
    const link = screen.getByRole('link', { name: 'Download levelrail-ca.cer' })
    expect(link.getAttribute('href')).toBe(
      '/api/v1/tls/internal-ca/file?format=cer',
    )
  })

  it('offers Windows the certificate file and the asking command', () => {
    stubLink(200, {})
    mount('Windows')
    expect(screen.getByRole('dialog')).toHaveTextContent(
      /certs internal-ca trust --apply/,
    )
    expect(
      screen.getByRole('link', { name: 'Download levelrail-ca.cer' }),
    ).toBeTruthy()
  })
})

import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { DomainTLSCertControl } from './DomainTLSCertControl'
import {
  jsonResponse,
  renderWithProviders,
  stubFetch,
} from '../test/proxyTestUtils'

describe('DomainTLSCertControl', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows state and hint always and opens the form on Edit', async () => {
    const user = userEvent.setup()
    stubFetch({
      'GET /api/v1/apps/web/domains/app.example.com/tls-cert': () =>
        jsonResponse({ domain: 'app.example.com', enabled: false }),
    })
    renderWithProviders(
      <DomainTLSCertControl appName="web" domain="app.example.com" />,
    )
    const toggle = await screen.findByRole('button', {
      name: 'Add certificate',
    })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    expect(
      screen.getByText(
        'Only needed if you bought a certificate. Otherwise certificates are issued automatically.',
      ),
    ).toBeInTheDocument()
    expect(screen.queryByLabelText('Certificate (PEM)')).not.toBeInTheDocument()
    expect(screen.queryByLabelText('Private key (PEM)')).not.toBeInTheDocument()

    await user.click(toggle)
    expect(screen.getByLabelText('Certificate (PEM)')).toBeInTheDocument()
    expect(screen.getByLabelText('Private key (PEM)')).toBeInTheDocument()
  })

  it('shows the Automatic TLS badge only when the platform issues the certificate', async () => {
    stubFetch({
      'GET /api/v1/apps/web/domains/app.example.com/tls-cert': () =>
        jsonResponse({ domain: 'app.example.com', enabled: false }),
    })
    const first = renderWithProviders(
      <DomainTLSCertControl appName="web" domain="app.example.com" />,
    )
    expect(await screen.findByText('Automatic TLS')).toBeInTheDocument()
    first.unmount()
    renderWithProviders(
      <DomainTLSCertControl
        appName="web"
        domain="app.example.com"
        autoIssued={false}
      />,
    )
    await screen.findByRole('button', { name: 'Add certificate' })
    expect(screen.queryByText('Automatic TLS')).not.toBeInTheDocument()
  })
})

describe('failed load', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('offers a retry and never reports the setting as off', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('{}', { status: 500 }))),
    )
    renderWithProviders(
      <DomainTLSCertControl appName="web" domain="app.example.com" />,
    )
    expect(
      await screen.findByRole('button', { name: /retry/i }),
    ).toBeInTheDocument()
    expect(screen.queryByText('Automatic TLS')).not.toBeInTheDocument()
  })
})

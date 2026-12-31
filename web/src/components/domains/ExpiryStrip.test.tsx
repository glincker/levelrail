import type { ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import domainsEn from '../../locales/en/domains.json'
import type { CertificateStatus } from '../../queries/certificates'
import type { Domain } from '../../queries/domains'
import { expiryMarks } from './domainStats'
import { ExpiryStrip } from './ExpiryStrip'

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
  Link: ({ children }: { children: ReactNode }) => <a href="#">{children}</a>,
}))

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['domains'],
  defaultNS: 'domains',
  resources: { en: { domains: domainsEn } },
  interpolation: { escapeValue: false },
})

const domain = (name: string, days: number) =>
  ({ domain: name, service_name: 'web', tls_days_left: days }) as Domain

const internal = {
  domain: 'lan.example.com',
  issuer: 'Caddy Local Authority',
  source: 'acme',
} as CertificateStatus

describe('expiry strip', () => {
  const marks = expiryMarks(
    [
      domain('ok.example.com', 60),
      domain('lan.example.com', 0),
      domain('soon.example.com', 3),
      { domain: 'plain.example.com' } as Domain,
    ],
    new Map([[internal.domain, internal]]),
  )

  it('leaves out internal and missing certificates', () => {
    expect(marks.map((m) => m.domain)).toEqual([
      'soon.example.com',
      'ok.example.com',
    ])
  })

  it('names each mark with its state and links to the domain', () => {
    render(<ExpiryStrip marks={marks} />)
    const link = screen.getByRole('link', {
      name: /soon\.example\.com.*expiring soon/i,
    })
    expect(link.getAttribute('href')).toBe('/domains/soon.example.com?app=web')
  })

  it('keeps certificates of one day on a single tab stop', async () => {
    const same = expiryMarks(
      Array.from({ length: 40 }, (_, i) =>
        domain(`d${String(i)}.example.com`, 5),
      ),
      new Map(),
    )
    const user = userEvent.setup()
    render(<ExpiryStrip marks={same} />)
    const group = screen.getByRole('button', {
      name: /40 certificates.*40 expiring/i,
    })
    await user.tab()
    expect(document.activeElement).toBe(group)
    await user.tab()
    expect(document.activeElement).not.toBe(group)
    expect(screen.queryAllByRole('link')).toHaveLength(0)
    await user.click(group)
    expect(await screen.findByText(/and 32 more/i)).toBeTruthy()
  })

  it('renders nothing without certificates', () => {
    const { container } = render(<ExpiryStrip marks={[]} />)
    expect(container.firstChild).toBeNull()
  })
})

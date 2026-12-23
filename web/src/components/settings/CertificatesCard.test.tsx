import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { CertificatesCard } from './CertificatesCard'

const data = vi.hoisted(() => ({
  certificates: [] as { domain: string; status: string }[],
}))

vi.mock('@/queries/certificates', () => ({
  useCertificates: () => ({ data: data.certificates }),
}))
vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children }: { to: string; children?: ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))

describe('CertificatesCard', () => {
  it('shows one state line and a link instead of the certificate list', () => {
    data.certificates = [
      { domain: 'a.example.com', status: 'healthy' },
      { domain: 'b.example.com', status: 'expired' },
    ]
    render(<CertificatesCard embedded />)
    expect(
      screen.getByText('general.sections.certificates.attention'),
    ).toBeTruthy()
    expect(screen.queryByText('a.example.com')).toBeNull()
    expect(
      screen
        .getByText('general.sections.certificates.manage')
        .closest('a')
        ?.getAttribute('href'),
    ).toBe('/domains/certificates')
  })
})

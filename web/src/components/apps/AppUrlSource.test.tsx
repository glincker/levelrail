import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { ingressSettingsKeys } from '../../queries/domains'
import { AppUrlSource } from './AppUrlSource'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="#">{children}</a>,
}))
vi.mock('react-i18next', () => ({
  useTranslation: () => ({ t: (key: string) => key }),
}))

function show(host: string) {
  const qc = new QueryClient()
  qc.setQueryData(ingressSettingsKeys.all, {
    apps_base_domain: 'apps.example.com',
    public_https_port: 8443,
  })
  return render(
    <QueryClientProvider client={qc}>
      <AppUrlSource domains={[host]} />
    </QueryClientProvider>,
  )
}

describe('AppUrlSource', () => {
  it('tells a base domain URL from an own domain', () => {
    const first = show('web.apps.example.com')
    expect(screen.getByText('urlSource.base')).toBeTruthy()
    first.unmount()
    show('shop.example.org')
    expect(screen.getByText('urlSource.own')).toBeTruthy()
    expect(
      screen.getByRole('link', { name: 'shop.example.org' }),
    ).toHaveAttribute('href', 'https://shop.example.org:8443')
  })
})

import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import quotaHeadroomEn from '../../locales/en/quotaHeadroom.json'
import type { QuotaResource } from '../../queries/quotas'
import { QuotaHeadroomNote } from './QuotaHeadroomNote'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['quotaHeadroom'],
  defaultNS: 'quotaHeadroom',
  resources: { en: { quotaHeadroom: quotaHeadroomEn } },
  interpolation: { escapeValue: false },
})

const base = {
  headroom: [
    { resource: 'apps', left: 3, unlimited: false },
    { resource: 'memory', left: 512 * 1048576, unlimited: false },
    { resource: 'cpu', left: 0, unlimited: false },
    { resource: 'databases', left: 0, unlimited: true },
  ],
} as unknown as QuotaResource

describe('QuotaHeadroomNote', () => {
  it('shows how much fits per limit', () => {
    render(<QuotaHeadroomNote q={base} k="apps" />)
    render(<QuotaHeadroomNote q={base} k="memory" />)
    render(<QuotaHeadroomNote q={base} k="cpu" />)
    expect(screen.getByText('Room for 3 more')).toBeInTheDocument()
    expect(screen.getByText('512 MB free')).toBeInTheDocument()
    expect(screen.getByText('No room left')).toBeInTheDocument()
  })

  it('renders nothing when unlimited or absent', () => {
    const a = render(<QuotaHeadroomNote q={base} k="databases" />)
    expect(a.container).toBeEmptyDOMElement()
    const b = render(
      <QuotaHeadroomNote q={{} as unknown as QuotaResource} k="apps" />,
    )
    expect(b.container).toBeEmptyDOMElement()
  })
})

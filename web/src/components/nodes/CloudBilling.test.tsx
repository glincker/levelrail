import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import nodeRetireEn from '../../locales/en/nodeRetire.json'
import nodesEn from '../../locales/en/nodes.json'
import { CloudPriceRow } from './CloudBilling'

void i18next.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { nodes: nodesEn, nodeRetire: nodeRetireEn } },
  interpolation: { escapeValue: false },
})

const size = { id: 's', name: 's', vcpus: 1, memory_mb: 1024, disk_gb: 20 }

describe('CloudPriceRow', () => {
  it('repeats the listed price with its currency', () => {
    render(
      <dl>
        <CloudPriceRow
          size={{ ...size, price_monthly: '4.90', currency: 'EUR' }}
        />
      </dl>,
    )
    expect(screen.getByRole('definition')).toHaveTextContent('4.90 EUR')
  })

  it('claims no price when the provider returned none', () => {
    const { container } = render(<CloudPriceRow size={size} />)
    expect(container).toBeEmptyDOMElement()
  })
})

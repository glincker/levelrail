import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import en from '../../locales/en/nodeCapacity.json'
import { ServerSectionLinks } from './ServerSectionLinks'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodeCapacity'],
  defaultNS: 'nodeCapacity',
  resources: { en: { nodeCapacity: en } },
  interpolation: { escapeValue: false },
})

describe('ServerSectionLinks', () => {
  it('links to each section anchor', () => {
    render(<ServerSectionLinks />)
    expect(screen.getByRole('link', { name: 'Drains' })).toHaveAttribute(
      'href',
      '#server-drains',
    )
    expect(screen.getAllByRole('link')).toHaveLength(6)
  })
})

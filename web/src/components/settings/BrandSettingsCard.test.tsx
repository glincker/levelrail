import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import commonEn from '../../locales/en/common.json'
import brandSettingsEn from '../../locales/en/brandSettings.json'
import { BrandSettingsCard } from './BrandSettingsCard'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'brandSettings'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, brandSettings: brandSettingsEn } },
  interpolation: { escapeValue: false },
})

const fields = {
  name: '',
  primary_color: '',
  primary_color_dark: '',
  logo_svg: '',
  support_url: '',
  support_email: '',
  docs_url: '',
  discussions_url: '',
}

describe('BrandSettingsCard', () => {
  it('shows the brand file value as the placeholder of an empty field', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json({
            overrides: fields,
            base: { ...fields, name: 'Filebrand' },
            effective: { ...fields, name: 'Filebrand' },
          }),
        ),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BrandSettingsCard />
      </QueryClientProvider>,
    )
    const input = await screen.findByLabelText('Product name')
    expect(input).toHaveAttribute('placeholder', 'Filebrand')
    expect(screen.getByRole('button', { name: 'Save brand' })).toBeDisabled()
  })
})

import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { TemplateInstallForm } from './TemplateInstallForm'
import composeEn from '../locales/en/compose.json'
import type { TemplateManifest } from '../types/compose'
import { createTestQueryClient } from '@/test/testQueryClient'

vi.mock('@tanstack/react-router', () => ({
  useNavigate: () => vi.fn(),
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['compose'],
  defaultNS: 'compose',
  resources: { en: { compose: composeEn } },
  interpolation: { escapeValue: false },
})

const manifest: TemplateManifest = {
  id: 'wikijs',
  name: 'Wiki.js',
  description: 'A wiki.',
  category: 'Productivity',
  documentation_url: 'https://example.com',
  env: [
    { key: 'TZ', label: 'Timezone', default: 'UTC' },
    { key: 'ADMIN_EMAIL', label: 'Admin email', required: true },
    { key: 'DB_PASSWORD', label: 'Database password', generate: 'password' },
  ],
  domains: [{ service: 'wiki', port: 3000 }],
}

function stubAccess() {
  vi.stubGlobal(
    'fetch',
    vi.fn(() =>
      Promise.resolve({
        ok: true,
        status: 200,
        json: () =>
          Promise.resolve({ current: { apps_base_domain: 'lab.example.com' } }),
        headers: new Headers({ 'Content-Type': 'application/json' }),
      } as unknown as Response),
    ),
  )
}

function wrap() {
  return render(
    <I18nextProvider i18n={testI18n}>
      <QueryClientProvider client={createTestQueryClient()}>
        <TemplateInstallForm manifest={manifest} />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('TemplateInstallForm defaults', () => {
  it('prefills defaults, domain, and keeps generated and optional fields out of the way', async () => {
    stubAccess()
    const { container } = wrap()
    expect(
      await screen.findByDisplayValue('wikijs.lab.example.com'),
    ).toBeInTheDocument()
    expect(screen.getByLabelText('Timezone')).toHaveValue('UTC')
    expect(container.querySelector('details')).not.toHaveAttribute('open')
    expect(screen.getByText('Advanced (1)')).toBeInTheDocument()
    expect(screen.queryByLabelText('Database password')).not.toBeInTheDocument()
    expect(
      screen.getByText(/Generated automatically and stored as a secret/),
    ).toBeInTheDocument()
    expect(screen.getByLabelText('Admin email')).toHaveAttribute(
      'aria-required',
      'true',
    )
  })
})

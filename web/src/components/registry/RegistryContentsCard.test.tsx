import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import buildCenterEn from '../../locales/en/buildCenter.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import { RegistryContentsCard } from './RegistryContentsCard'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    search,
    ...props
  }: {
    search: { image: string }
    'aria-label'?: string
  }) => <a {...props} href={`/apps/new?image=${search.image}`} />,
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['buildCenter'],
  defaultNS: 'buildCenter',
  resources: { en: { buildCenter: buildCenterEn } },
  interpolation: { escapeValue: false },
})

function renderCard() {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <RegistryContentsCard host="reg.example.com" />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RegistryContentsCard', () => {
  it('lists repositories and opens their tags', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          Response.json(
            url.includes('/tags')
              ? { tags: ['v1'] }
              : { repositories: ['web'] },
          ),
        ),
      ),
    )
    renderCard()

    await userEvent.click(await screen.findByRole('button', { name: 'web' }))

    expect(
      await screen.findByRole('button', { name: 'Copy the reference for v1' }),
    ).toBeInTheDocument()
    expect(screen.getByLabelText('Deploy v1')).toHaveAttribute(
      'href',
      '/apps/new?image=reg.example.com/web:v1',
    )
  })

  it('shows a load error, not an empty registry', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          Response.json({ error: 'registry unreachable' }, { status: 502 }),
        ),
      ),
    )
    renderCard()

    expect(await screen.findByRole('alert')).toHaveTextContent(
      'registry unreachable',
    )
    expect(screen.queryByText('No images pushed yet.')).toBeNull()
  })
})

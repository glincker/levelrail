import { render } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import commonEn from '../locales/en/common.json'
import nodesEn from '../locales/en/nodes.json'
import { BuildersGallery } from '../components/builders/BuildersGallery'
import { SCENARIO_NAMES, buildScenario } from './fixtures/scenarios'
import { DesignGallery } from './design/DesignGallery'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['common', 'nodes'],
  defaultNS: 'common',
  resources: { en: { common: commonEn, nodes: nodesEn } },
  interpolation: { escapeValue: false },
})

vi.mock('@tanstack/react-router', async (orig) => {
  const mod = await orig<typeof import('@tanstack/react-router')>()
  return {
    ...mod,
    Link: ({ children }: { children?: React.ReactNode }) => (
      <a href="/">{children}</a>
    ),
  }
})

afterEach(() => vi.restoreAllMocks())

function wrap(node: React.ReactNode) {
  return (
    <QueryClientProvider client={new QueryClient()}>{node}</QueryClientProvider>
  )
}

describe('scenario smoke', () => {
  it.each(SCENARIO_NAMES)(
    'renders the builders gallery for %s without console errors',
    (name) => {
      const errors = vi
        .spyOn(console, 'error')
        .mockImplementation(() => undefined)
      const data = buildScenario(name)
      const { container } = render(
        wrap(
          <BuildersGallery builders={data.builders} onAdd={() => undefined} />,
        ),
      )
      expect(container.firstChild).not.toBeNull()
      expect(errors).not.toHaveBeenCalled()
    },
  )

  it('renders the design gallery without console errors', () => {
    const errors = vi
      .spyOn(console, 'error')
      .mockImplementation(() => undefined)
    const { getByText } = render(wrap(<DesignGallery />))
    expect(getByText('Design states (dev only)')).toBeTruthy()
    expect(errors).not.toHaveBeenCalled()
  })
})

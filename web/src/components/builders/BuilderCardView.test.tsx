import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import nodesEn from '../../locales/en/nodes.json'
import deploysEn from '../../locales/en/deploys.json'
import { BUILDER_FIXTURES } from '../../test/fixtures/builders'
import { BuildersGallery } from './BuildersGallery'

vi.mock('@tanstack/react-router', async (orig) => ({
  ...(await orig<typeof import('@tanstack/react-router')>()),
  Link: ({ children }: { children?: React.ReactNode }) => (
    <a href="/">{children}</a>
  ),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['nodes', 'deploys'],
  defaultNS: 'nodes',
  resources: { en: { nodes: nodesEn, deploys: deploysEn } },
  interpolation: { escapeValue: false },
})

function view(builders: typeof BUILDER_FIXTURES) {
  return render(
    <I18nextProvider i18n={i18n}>
      <BuildersGallery builders={builders} onAdd={vi.fn()} />
    </I18nextProvider>,
  )
}

describe('BuildersGallery', () => {
  it('renders a card per fixture with arch chips and a final add slot', () => {
    view(BUILDER_FIXTURES)
    expect(screen.getByText('mac-studio')).toBeInTheDocument()
    expect(screen.getAllByText('arm64')).toHaveLength(2)
    expect(
      screen.getByRole('button', { name: 'Add another builder' }),
    ).toBeInTheDocument()
  })

  it('shows one real call to action slot, not a loading skeleton, when empty', () => {
    view([])
    expect(screen.getByText('Build off this server')).toBeInTheDocument()
    // The labelled second tile is CSS hidden below the lg container width.
    expect(screen.getAllByRole('button')).toHaveLength(2)
    expect(screen.getByText('Add another builder')).toBeInTheDocument()
  })
})

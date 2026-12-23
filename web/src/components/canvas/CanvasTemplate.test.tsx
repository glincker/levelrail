import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/canvas.json'
import { withComposeGhosts } from '../../lib/canvasComposeGhosts'
import { CanvasTemplateDialog, type TemplateStaged } from './CanvasTemplate'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['canvas'],
  defaultNS: 'canvas',
  resources: { en: { canvas: en } },
  interpolation: { escapeValue: false },
})

const LIST = [
  { id: 'blog', name: 'Blog', installable: true },
  { id: 'static', name: 'Static', installable: false },
]
const DETAIL = { id: 'blog', name: 'Blog', compose: 'services: {}' }
const PREVIEW = {
  valid: true,
  services: [
    { key: 'web', image: 'ghost', depends_on: ['db'] },
    { key: 'db', image: 'mysql' },
  ],
}

function json(body: unknown) {
  return Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
}

describe('CanvasTemplateDialog', () => {
  beforeEach(() => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url.endsWith('/compose/preview')) return json(PREVIEW)
        if (url.endsWith('/service-templates/blog')) return json(DETAIL)
        return json(LIST)
      }),
    )
  })
  afterEach(() => vi.unstubAllGlobals())

  it('stages the template services as ghosts with their edge', async () => {
    const onStaged = vi.fn<(s: TemplateStaged) => void>()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <CanvasTemplateDialog
            onOpenChange={() => undefined}
            onStaged={onStaged}
          />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    const select = await screen.findByLabelText('Template')
    await waitFor(() =>
      expect(screen.getByRole('option', { name: 'Blog' })).toBeTruthy(),
    )
    expect(screen.queryByRole('option', { name: 'Static' })).toBeNull()
    await userEvent.selectOptions(select, 'blog')
    await userEvent.click(
      screen.getByRole('button', { name: 'Preview on map' }),
    )
    await waitFor(() => expect(onStaged).toHaveBeenCalled())
    const graph = withComposeGhosts(
      { nodes: [], edges: [] },
      onStaged.mock.calls[0]![0].preview,
    )
    expect(graph.nodes.map((n) => `${n.label}:${n.ghost}`)).toEqual([
      'web:true',
      'db:true',
    ])
    expect(graph.edges).toHaveLength(1)
  })
})

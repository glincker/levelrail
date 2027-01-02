import { useState } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import {
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/canvas.json'
import common from '../../locales/en/common.json'
import { oversizedFile, unreadableFile } from '../../test/badFiles'
import { withComposeGhosts } from '../../lib/canvasComposeGhosts'
import type { ComposePreview } from '../../types/compose'
import {
  CanvasComposeDialog,
  CanvasComposeReview,
  type ComposeStaged,
} from './CanvasCompose'

const PREVIEW: ComposePreview = {
  valid: true,
  services: [
    { key: 'web', image: 'nginx', port: 80, depends_on: ['db'] },
    { key: 'db', image: 'postgres:16', volumes: ['pg:/var/lib/postgresql'] },
  ],
  warnings: ['restart: is ignored'],
}

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['canvas'],
  defaultNS: 'canvas',
  resources: { en: { canvas: en, common } },
  interpolation: { escapeValue: false },
})

function Harness() {
  const [staged, setStaged] = useState<ComposeStaged | null>(null)
  const graph = withComposeGhosts(
    { nodes: [], edges: [] },
    staged?.preview ?? null,
  )
  return (
    <>
      <CanvasComposeDialog
        open={staged === null}
        onOpenChange={() => undefined}
        defaultName="demo"
        onStaged={setStaged}
      />
      <ul aria-label="ghosts">
        {graph.nodes.map((n) => (
          <li key={n.id}>{`${n.label}:${n.ghost ? 'ghost' : 'real'}`}</li>
        ))}
        {graph.edges.map((e) => (
          <li key={`${e.from}${e.to}`}>{`${e.from}->${e.to}`}</li>
        ))}
      </ul>
      {staged ? (
        <CanvasComposeReview
          staged={staged}
          projectId="p1"
          onClose={() => setStaged(null)}
        />
      ) : null}
    </>
  )
}

const calls: string[] = []
let createStatus = 200
beforeEach(() => {
  calls.length = 0
  createStatus = 200
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) => {
      calls.push(url)
      if (url.includes('/compose?') && createStatus === 409) {
        return Promise.resolve(
          new Response(
            JSON.stringify({ error: 'a stack named demo already exists' }),
            {
              status: 409,
            },
          ),
        )
      }
      const json = (body: unknown) =>
        Promise.resolve(new Response(JSON.stringify(body), { status: 200 }))
      if (url === '/api/v1/compose/preview') return json(PREVIEW)
      if (url.endsWith('/project')) return json({})
      return json({ app_id: 'a', services: [{ name: 'demo-web' }] })
    }),
  )
})
afterEach(() => vi.unstubAllGlobals())

const view = () =>
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <Harness />
      </I18nextProvider>
    </QueryClientProvider>,
  )

describe('CanvasCompose', () => {
  it('previews into ghosts with edges, creates through compose import, cancel clears', async () => {
    const user = userEvent.setup()
    view()
    await user.click(screen.getByLabelText('Compose file'))
    await user.paste('services:\n  web:\n    image: nginx')
    await user.click(screen.getByRole('button', { name: 'Preview on map' }))

    expect(await screen.findByText('web:ghost')).toBeTruthy()
    expect(screen.getByText('db:ghost')).toBeTruthy()
    expect(screen.getByText('app:web->app:db')).toBeTruthy()
    expect(screen.getByText('restart: is ignored')).toBeTruthy()
    expect(calls).toContain('/api/v1/compose/preview')

    await user.click(screen.getByRole('button', { name: 'Create' }))
    await waitFor(() =>
      expect(calls).toContain(
        '/api/v1/apps/demo/compose?create_only=true&project_id=p1',
      ),
    )
    await waitFor(() => expect(screen.queryByText('web:ghost')).toBeNull())
    expect(calls.some((c) => c.endsWith('/project'))).toBe(false)
  })

  it('a taken stack name shows the conflict and focuses the name field', async () => {
    const user = userEvent.setup()
    createStatus = 409
    view()
    await user.click(screen.getByLabelText('Compose file'))
    await user.paste('services:\n  web:\n    image: nginx')
    await user.click(screen.getByRole('button', { name: 'Preview on map' }))
    await screen.findByText('web:ghost')
    await user.click(screen.getByRole('button', { name: 'Create' }))

    expect(await screen.findByText(/A stack named demo exists/)).toBeTruthy()
    await waitFor(() =>
      expect(document.activeElement).toBe(
        screen.getByLabelText('New stack name'),
      ),
    )
    expect(screen.getByText('web:ghost')).toBeTruthy()
  })

  it('keeps the yaml and says why a file was not loaded', async () => {
    view()
    const box = screen.getByLabelText('Compose file')
    fireEvent.change(box, { target: { value: 'kept' } })
    for (const [file, message] of [
      [oversizedFile('big.yaml'), /That file is over \d+ KB/],
      [unreadableFile('gone.yaml'), 'gone.yaml could not be read.'],
    ] as const) {
      fireEvent.change(screen.getByLabelText('Compose file upload'), {
        target: { files: [file] },
      })
      await screen.findByText(message)
      expect(box).toHaveValue('kept')
    }
  })

  it('cancel removes the ghosts', async () => {
    const user = userEvent.setup()
    view()
    await user.click(screen.getByLabelText('Compose file'))
    await user.paste('services: {}')
    await user.click(screen.getByRole('button', { name: 'Preview on map' }))
    await screen.findByText('web:ghost')
    await user.click(
      within(screen.getByRole('region', { name: 'Compose review' })).getByRole(
        'button',
        { name: 'Cancel' },
      ),
    )
    expect(screen.queryByText('web:ghost')).toBeNull()
  })
})

function TriggerHarness() {
  const [open, setOpen] = useState(false)
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}>
        Paste compose
      </button>
      {open ? (
        <CanvasComposeDialog
          open
          onOpenChange={setOpen}
          defaultName="demo"
          onStaged={() => undefined}
        />
      ) : null}
    </>
  )
}

describe('CanvasCompose focus', () => {
  it('returns focus to the trigger after Escape and Cancel', async () => {
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <TriggerHarness />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    const trigger = screen.getByRole('button', { name: 'Paste compose' })
    for (const close of ['escape', 'cancel']) {
      await user.click(trigger)
      await screen.findByLabelText('Compose file')
      if (close === 'escape') await user.keyboard('{Escape}')
      else await user.click(screen.getByRole('button', { name: 'Cancel' }))
      await waitFor(() => expect(document.activeElement).toBe(trigger))
    }
  })
})

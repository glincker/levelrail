import { describe, expect, it, vi } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { createInstance } from 'i18next'
import compose from '../locales/en/compose.json'
import { CreateComposeFields } from './CreateComposeFields'

vi.mock('../queries/nodes', () => ({ useNodeListOptional: () => ({}) }))
vi.mock('./NodePicker', () => ({ NodePicker: () => null }))
vi.mock('./NodeTargetChip', () => ({ NodeTargetChip: () => null }))
vi.mock('./ComposePreviewPanel', () => ({ ComposePreviewPanel: () => null }))
vi.mock('../hooks/useNodeParam', () => ({
  useNodeParam: () => ({ status: 'none' }),
}))

describe('compose wizard required variables', () => {
  it('asks for a missing variable and sends it on the next deploy', async () => {
    const bodies: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((_url: string, init?: RequestInit) => {
        if (init?.method !== 'POST') {
          return Promise.resolve(new Response('{}', { status: 404 }))
        }
        bodies.push(init.body as string)
        return Promise.resolve(
          new Response(
            JSON.stringify({
              error: 'required variable(s) not set: DB_HOST',
              missing_variables: [{ name: 'DB_HOST', message: 'set the host' }],
            }),
            { status: 400 },
          ),
        )
      }),
    )
    const i18n = createInstance()
    void i18n.use(initReactI18next).init({
      lng: 'en',
      resources: { en: { compose } },
      defaultNS: 'compose',
    })
    const user = userEvent.setup()
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <CreateComposeFields open onCreated={vi.fn()} />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    await user.type(screen.getByLabelText(/^name$/i), 'shop')
    await user.type(screen.getByLabelText(/^compose.yaml$/i), 'services:')
    await user.click(screen.getByRole('button', { name: /^deploy$/i }))
    await user.type(await screen.findByLabelText('DB_HOST'), 'db')
    await user.click(screen.getByRole('button', { name: /^deploy$/i }))
    await waitFor(() => {
      expect(bodies).toHaveLength(2)
    })
    expect(JSON.parse(bodies[1] ?? '{}')).toMatchObject({
      variables: { DB_HOST: 'db' },
    })
  })
})

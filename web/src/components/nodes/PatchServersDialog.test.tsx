import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import nodePatchEn from '../../locales/en/nodePatch.json'
import patchBatchEn from '../../locales/en/patchBatch.json'
import { createTestQueryClient } from '@/test/testQueryClient'
import type { NodeResource } from '../../types/nodeDetail'
import PatchServersDialog from './PatchServersDialog'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['nodePatch', 'patchBatch'],
  defaultNS: 'nodePatch',
  resources: { en: { nodePatch: nodePatchEn, patchBatch: patchBatchEn } },
  interpolation: { escapeValue: false },
})

const nodes = [
  { id: 'local', name: 'main', is_local: true },
  { id: 'n1', name: 'worker', is_local: false },
] as NodeResource[]

function reply(body: unknown, status = 200) {
  return Promise.resolve(new Response(JSON.stringify(body), { status }))
}

afterEach(() => vi.unstubAllGlobals())

describe('PatchServersDialog', () => {
  it('previews the picked servers and starts them with the main one last', async () => {
    let sent = ''
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (url.endsWith('/patch/preview')) {
          const id = url.split('/')[4]
          return reply({
            preview_id: `p-${id}`,
            packages: [{ name: 'openssl' }],
          })
        }
        if (init?.method === 'POST') {
          sent = init.body as string
          return reply({ batch: null }, 202)
        }
        return reply({ batch: null })
      }),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <PatchServersDialog nodes={nodes} onClose={() => undefined} />
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByRole('checkbox', { name: /main/ }))
    fireEvent.click(screen.getByRole('checkbox', { name: /worker/ }))
    const preview = screen.getByRole('button', { name: 'Preview' })
    await waitFor(() => expect(preview).toBeEnabled())
    fireEvent.click(preview)
    fireEvent.change(await screen.findByLabelText('Type APPLY to confirm'), {
      target: { value: 'APPLY' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Update 2 servers' }))
    await waitFor(() => expect(sent).not.toBe(''))
    expect(JSON.parse(sent)).toEqual({
      confirm: true,
      servers: [
        { node_id: 'n1', preview_id: 'p-n1' },
        { node_id: 'local', preview_id: 'p-local' },
      ],
    })
  })

  it('asks the control plane to stop a running update', async () => {
    let stopped = ''
    const batch = { id: 'b1', status: 'running', servers: [] }
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'POST') stopped = url
        return reply({ batch })
      }),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <PatchServersDialog nodes={nodes} onClose={() => undefined} />
      </QueryClientProvider>,
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Stop after this server' }),
    )
    await waitFor(() => expect(stopped).toBe('/api/v1/nodes/patch-batch/stop'))
  })

  it('shows app state and re-previews the servers left after a stop', async () => {
    const previewed: string[] = []
    const batch = {
      id: 'b1',
      status: 'stopped',
      servers: [
        {
          node_id: 'n1',
          name: 'worker',
          status: 'succeeded',
          already_down: ['old'],
        },
        { node_id: 'local', name: 'main', status: 'skipped' },
      ],
    }
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        if (url.endsWith('/patch/preview')) {
          previewed.push(url.split('/')[4] ?? '')
          return reply({ preview_id: 'p', packages: [{ name: 'openssl' }] })
        }
        return reply({ batch })
      }),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <PatchServersDialog nodes={nodes} onClose={() => undefined} />
      </QueryClientProvider>,
    )
    expect(
      await screen.findByText('Apps already down before this update: old'),
    ).toBeInTheDocument()
    fireEvent.click(
      screen.getByRole('button', { name: 'Update the remaining server' }),
    )
    await screen.findByLabelText('Type APPLY to confirm')
    expect(previewed).toEqual(['local'])
  })
})

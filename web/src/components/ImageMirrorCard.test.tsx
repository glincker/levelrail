import { fireEvent, screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../test/renderWithQuery'
import { ImageMirrorCard } from './ImageMirrorCard'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('ImageMirrorCard', () => {
  it('saves rules as a list and leaves the all pulls switch off', async () => {
    const puts: [string, unknown][] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) => {
        if (init?.method === 'PUT') {
          puts.push([url, JSON.parse(init.body as string)])
          return Promise.resolve(Response.json({}))
        }
        return Promise.resolve(
          Response.json({
            settings: [
              { key: 'registry.mirror_prefix', value: '' },
              { key: 'registry.mirror_all_pulls', value: false },
              { key: 'registry.mirror_rules', value: [] },
              { key: 'registry.mirror_credential', value: '' },
            ],
          }),
        )
      }),
    )
    renderWithQueryI18n(<ImageMirrorCard credentialNames={['art']} />)

    const rules = await screen.findByLabelText(/per registry/i)
    fireEvent.change(rules, {
      target: { value: 'docker.io=art.example.com/hub\n' },
    })
    fireEvent.click(screen.getByRole('button', { name: /save/i }))

    await waitFor(() => {
      expect(puts).toEqual([
        [
          '/api/v1/settings/runtime/registry.mirror_rules',
          { value: ['docker.io=art.example.com/hub'] },
        ],
      ])
    })
  })
})

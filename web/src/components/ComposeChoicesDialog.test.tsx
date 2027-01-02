import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, screen, waitFor } from '@testing-library/react'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ComposeChoicesDialog } from './ComposeChoicesDialog'

const saved = { service: 'db', container_port: 5432, mode: 'keep' }

function stub(put: () => Response, choices: unknown[] = [saved]) {
  const fetchMock = vi.fn<typeof fetch>((_url, init) =>
    Promise.resolve(
      init?.method === 'PUT'
        ? put()
        : new Response(JSON.stringify({ choices })),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  renderWithQueryI18n(<ComposeChoicesDialog appId="shop" />)
  fireEvent.click(screen.getByRole('button', { name: 'Port choices' }))
  return fetchMock
}

async function skipAndSave() {
  fireEvent.change(
    await screen.findByRole('combobox', { name: 'How to reach db 5432' }),
    { target: { value: 'skip' } },
  )
  fireEvent.click(screen.getByRole('button', { name: 'Save and redeploy' }))
}

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('ComposeChoicesDialog', () => {
  it('saves only the changed ports', async () => {
    const fetchMock = stub(() => new Response('{}'))
    await skipAndSave()
    await waitFor(() => {
      const put = fetchMock.mock.calls.find((c) => c[1]?.method === 'PUT')
      expect(put?.[1]?.body).toBe(
        JSON.stringify({ choices: [{ ...saved, mode: 'skip' }] }),
      )
    })
  })

  it('shows a refused save', async () => {
    stub(
      () =>
        new Response(JSON.stringify({ error: 'not allowed' }), {
          status: 403,
        }),
    )
    await skipAndSave()
    expect((await screen.findByRole('alert')).textContent).toMatch(
      /not allowed/,
    )
  })

  it('says when nothing is saved', async () => {
    stub(() => new Response('{}'), [])
    expect(
      await screen.findByText('No ports are published or routed.'),
    ).toBeTruthy()
  })

  it('brings a skipped port back as in the file', async () => {
    const skipped = {
      suggestion: {
        service: 'web',
        container_port: 80,
        protocol: 'tcp',
        mode: 'domain',
      },
    }
    const fetchMock = vi.fn<typeof fetch>((input, init) => {
      const url = input instanceof Request ? input.url : input.toString()
      let body: unknown = { revision: 1 }
      if (url.endsWith('/choices')) body = { choices: [] }
      else if (url.includes('/revisions/')) body = { compose: 'services: {}' }
      else if (url.includes('/preview')) {
        body = { services: [{ key: 'web', ports: [skipped] }] }
      }
      return Promise.resolve(
        new Response(init?.method === 'PUT' ? '{}' : JSON.stringify(body)),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(<ComposeChoicesDialog appId="shop" />)
    fireEvent.click(screen.getByRole('button', { name: 'Port choices' }))
    fireEvent.click(
      await screen.findByRole('button', {
        name: 'Use as in the file for web:80/tcp',
      }),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Save and redeploy' }))
    await waitFor(() => {
      const put = fetchMock.mock.calls.find((c) => c[1]?.method === 'PUT')
      expect(put?.[1]?.body).toBe(
        JSON.stringify({
          choices: [
            {
              service: 'web',
              container_port: 80,
              protocol: 'tcp',
              mode: 'file',
            },
          ],
        }),
      )
    })
  })
})

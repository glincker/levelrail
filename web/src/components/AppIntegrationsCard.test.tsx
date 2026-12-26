import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../test/renderInRouter'
import { AppIntegrationsCard } from './AppIntegrationsCard'
import '@/test/allI18n'

describe('AppIntegrationsCard', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('offers a restart after detaching an integration', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string, init?: RequestInit) =>
        Promise.resolve(
          init?.method === 'DELETE'
            ? new Response(null, { status: 204 })
            : Response.json(
                url === '/api/v1/integrations'
                  ? []
                  : [{ id: 'i', integration_key: 'sentry', name: 'Sentry' }],
              ),
        ),
      ),
    )
    await renderInRouter(<AppIntegrationsCard appName="web" />)
    await userEvent.click(
      await screen.findByRole('button', { name: /disconnect|detach/i }),
    )
    const confirm = await screen.findAllByRole('button', { name: /^detach$/i })
    await userEvent.click(confirm[confirm.length - 1]!)
    expect(
      await screen.findByRole('button', { name: 'Restart to apply' }),
    ).toBeInTheDocument()
  })
})

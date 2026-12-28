import { render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { SavedCommandsCard } from './SavedCommandsCard'
import i18n from '@/i18n'

await i18n.loadNamespaces('savedCommands')

describe('SavedCommandsCard', () => {
  it('disables a command the caller may not run', async () => {
    vi.stubGlobal('fetch', () =>
      Promise.resolve(
        Response.json([
          { name: 'seed', confirm: true, run_ability: 'root', can_run: false },
        ]),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SavedCommandsCard appName="web" />
      </QueryClientProvider>,
    )
    const run = await screen.findByRole('button', { name: /seed/ })
    expect(run.hasAttribute('disabled')).toBe(true)
    vi.unstubAllGlobals()
  })
})

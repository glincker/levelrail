import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it, vi } from 'vitest'
import { SavedCommandsCard } from './SavedCommandsCard'
import { Toaster } from '@/components/ui/toast'
import i18n from '@/i18n'

await i18n.loadNamespaces('savedCommands')

const copyText = vi.hoisted(() => vi.fn(() => Promise.resolve()))
vi.mock('@/lib/clipboard', () => ({ copyText }))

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

  it('sends no delete when a removal is undone', async () => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(
        Response.json([
          { name: 'seed', confirm: true, run_ability: 'root', can_run: true },
        ]),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SavedCommandsCard appName="web" />
        <Toaster />
      </QueryClientProvider>,
    )
    fireEvent.click(await screen.findByRole('button', { name: 'Remove' }))
    expect(screen.queryByRole('button', { name: 'Run seed' })).toBeNull()
    fireEvent.click(await screen.findByRole('button', { name: 'Undo' }))
    expect(await screen.findByRole('button', { name: 'Run seed' })).toBeTruthy()
    expect(
      fetchMock.mock.calls.some(([, init]) => init?.method === 'DELETE'),
    ).toBe(false)
    vi.unstubAllGlobals()
  })

  it('copies a command and duplicates it with an empty name', async () => {
    vi.stubGlobal('fetch', () =>
      Promise.resolve(
        Response.json([
          {
            name: 'seed',
            command: 'bin/seed --all',
            confirm: true,
            run_ability: 'root',
            can_run: true,
          },
        ]),
      ),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <SavedCommandsCard appName="web" />
      </QueryClientProvider>,
    )
    fireEvent.click(
      await screen.findByRole('button', { name: 'Copy command seed' }),
    )
    expect(copyText).toHaveBeenCalledWith(
      'bin/seed --all',
      expect.any(Function),
    )
    fireEvent.click(screen.getByRole('button', { name: 'Duplicate seed' }))
    expect(await screen.findByLabelText('Command')).toHaveValue(
      'bin/seed --all',
    )
    expect(screen.getByLabelText('Name')).toHaveValue('')
    vi.unstubAllGlobals()
  })
})

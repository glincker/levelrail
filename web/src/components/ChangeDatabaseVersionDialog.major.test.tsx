import { QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ChangeDatabaseVersionDialog } from './ChangeDatabaseVersionDialog'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

function refuse(engine: string, next: string) {
  vi.stubGlobal(
    'fetch',
    vi.fn((_input: string, init?: RequestInit) =>
      init?.method === 'PUT'
        ? Promise.resolve(
            new Response(
              JSON.stringify({ error: 'use POST .../major-upgrade' }),
              { status: 409 },
            ),
          )
        : new Promise<Response>(() => {}),
    ),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>
        <ChangeDatabaseVersionDialog
          name="db"
          engine={engine}
          currentVersion="16.3"
        />
      </AllI18n>
    </QueryClientProvider>,
  )
  fireEvent.click(screen.getByRole('button', { name: /Change/ }))
  fireEvent.change(screen.getByPlaceholderText('16.4'), {
    target: { value: next },
  })
  fireEvent.click(screen.getByRole('button', { name: /^Change version$/ }))
}

describe('ChangeDatabaseVersionDialog major refusal', () => {
  it('offers to plan a major upgrade', async () => {
    refuse('postgres', '17')
    expect(await screen.findByText('Plan major upgrade')).toBeInTheDocument()
  })

  it.each([
    ['redis', '17'],
    ['postgres', '16.4'],
  ])('shows no button for %s %s', async (engine, next) => {
    refuse(engine, next)
    expect(await screen.findByRole('alert')).toBeInTheDocument()
    expect(screen.queryByText('Plan major upgrade')).toBeNull()
  })
})

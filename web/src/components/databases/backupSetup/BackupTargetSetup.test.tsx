import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '@/i18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { BackupTargetSetup } from './BackupTargetSetup'

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('BackupTargetSetup', () => {
  it('shows the shared destination flow, the other types and cancel', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) =>
        Promise.resolve(
          Response.json(
            url.includes('/connections/compatible') ? { candidates: [] } : [],
          ),
        ),
      ),
    )
    const onCancel = vi.fn()
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <BackupTargetSetup onCreated={vi.fn()} onCancel={onCancel} />
      </QueryClientProvider>,
    )
    expect(
      await screen.findByRole('button', { name: 'Other destination types' }),
    ).toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Test' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: /cancel/i }))
    expect(onCancel).toHaveBeenCalled()
  })
})

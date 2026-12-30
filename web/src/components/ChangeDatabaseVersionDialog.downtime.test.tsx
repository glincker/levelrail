import { QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ChangeDatabaseVersionDialog } from './ChangeDatabaseVersionDialog'

afterEach(() => vi.unstubAllGlobals())

describe('ChangeDatabaseVersionDialog', () => {
  it('says the database is down during the change once a version is typed', () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => new Promise<Response>(() => {})),
    )
    render(
      <QueryClientProvider client={createTestQueryClient()}>
        <AllI18n>
          <ChangeDatabaseVersionDialog
            name="db"
            engine="postgres"
            currentVersion="16.3"
          />
        </AllI18n>
      </QueryClientProvider>,
    )
    fireEvent.click(screen.getByRole('button', { name: /Change/ }))
    expect(screen.queryByText(/unavailable until/)).toBeNull()
    fireEvent.change(screen.getByPlaceholderText('16.4'), {
      target: { value: '16.4' },
    })
    expect(screen.getByText(/starts again on 16.4/)).toBeTruthy()
  })
})

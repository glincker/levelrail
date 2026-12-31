import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { AskBar } from './AskBar'

vi.mock('../../hooks/useAbilities', () => ({
  useAbilities: () => ({ role: 'viewer', can: () => false }),
}))

const json = (value: unknown) =>
  new Response(JSON.stringify(value), {
    headers: { 'Content-Type': 'application/json' },
  })

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AskBar', () => {
  it('hands the statement to the editor and runs nothing', async () => {
    const posts: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === 'POST') {
          posts.push(input instanceof Request ? input.url : input.toString())
          return Promise.resolve(
            json({ reason: 'run', sql: 'SELECT 1', tables: 1 }),
          )
        }
        return Promise.resolve(
          json({
            enabled: true,
            database_enabled: true,
            configured: true,
            supported: true,
            sends: [],
            max_question_chars: 100,
          }),
        )
      }),
    )
    const onSql = vi.fn()
    const user = userEvent.setup()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <AllI18n>
          <AskBar databaseName="shop" onSql={onSql} />
        </AllI18n>
      </QueryClientProvider>,
    )
    await user.type(
      await screen.findByRole('textbox', {
        name: 'Question about this database',
      }),
      'how many',
    )
    await user.click(screen.getByRole('button', { name: 'Write SQL' }))
    await waitFor(() => {
      expect(onSql).toHaveBeenCalledWith('SELECT 1')
    })
    expect(posts).toEqual(['/api/v1/databases/shop/ask'])
  })
})

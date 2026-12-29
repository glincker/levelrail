import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { CrontabImportDialog } from './CrontabImportDialog'

afterEach(() => vi.unstubAllGlobals())

const job = (line: number, name: string, command: string) => ({
  line,
  name,
  command,
  schedule: '@daily',
  next_run: '2026-12-29T00:00:00Z',
})

function stubServer() {
  const posted: string[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      if (url.endsWith('/import-preview')) {
        return Promise.resolve(
          new Response(
            JSON.stringify({
              timezone: 'UTC',
              jobs: [
                { ...job(1, 'one-aa', 'one.sh'), user: 'postgres' },
                job(2, 'two-bb', 'two.sh'),
              ],
              skipped: [{ line: 3, code: 'reboot' }],
              env_names: [],
            }),
          ),
        )
      }
      const body = JSON.parse(init?.body as string) as { name: string }
      posted.push(body.name)
      return Promise.resolve(
        body.name === 'two-bb'
          ? new Response(JSON.stringify({ error: 'job limit' }), {
              status: 409,
            })
          : new Response(JSON.stringify({ id: 'j1' }), { status: 201 }),
      )
    }),
  )
  return posted
}

describe('CrontabImportDialog', () => {
  it('creates nothing until confirmed and reports a partial failure', async () => {
    const posted = stubServer()
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <CrontabImportDialog appName="web" onClose={() => {}} />
        </QueryClientProvider>
      </AllI18n>,
    )
    const user = userEvent.setup()
    await user.type(screen.getByLabelText('Crontab'), '@daily one.sh')
    await user.click(screen.getByRole('button', { name: 'Preview' }))
    expect(await screen.findByText('one.sh')).toBeInTheDocument()
    expect(screen.getByText(/Line 3:/)).toBeInTheDocument()
    expect(posted).toEqual([])
    expect(screen.getByText(/postgres/)).toBeInTheDocument()

    await user.click(
      screen.getByRole('button', { name: 'Create selected jobs (2)' }),
    )
    expect(await screen.findByText('Jobs created: 1')).toBeInTheDocument()
    expect(screen.getByText(/Stopped at line 2: job limit/)).toBeInTheDocument()
    expect(posted).toEqual(['one-aa', 'two-bb'])
    expect(
      screen.getByRole('button', { name: 'Create selected jobs (1)' }),
    ).toBeEnabled()
  })
})

import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { RollbackDialog } from './StackDialogs'

afterEach(() => {
  vi.unstubAllGlobals()
})

const json = (body: unknown, status = 200) =>
  new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })

describe('RollbackDialog dry run', () => {
  it('shows the plan first and only then runs the real rollback', async () => {
    const fetchMock = vi.fn((url: string, init?: RequestInit) => {
      if (url.includes('/settings/runtime')) {
        return Promise.resolve(
          json({
            settings: [{ key: 'stacks.revision_keep', value: 20 }],
            restart: {},
          }),
        )
      }
      const dry =
        (init?.body as string | undefined)?.includes('dry_run') === true
      return Promise.resolve(
        dry
          ? json({
              stack: 's',
              revision: 2,
              against: 'live',
              changes: [{ kind: 'app', name: 'web', action: 'update' }],
            })
          : json({ stack: 's', revision: { number: 4, status: 'applied' } }),
      )
    })
    vi.stubGlobal('fetch', fetchMock)
    renderWithQueryI18n(
      <RollbackDialog name="s" revision={2} onClose={vi.fn()} />,
    )
    expect(await screen.findByText('web')).toBeInTheDocument()
    expect(screen.getByText(/20 revisions are kept/)).toBeInTheDocument()
    const user = userEvent.setup()
    const confirm = screen.getByRole('button', { name: 'Roll back' })
    await waitFor(() => {
      expect(confirm).toBeEnabled()
    })
    await user.click(confirm)
    await waitFor(() => {
      const bodies = fetchMock.mock.calls
        .filter((c) => c[1]?.method === 'POST')
        .map((c) => c[1]?.body as string)
      expect(bodies).toEqual([JSON.stringify({ dry_run: true }), '{}'])
    })
  })
})

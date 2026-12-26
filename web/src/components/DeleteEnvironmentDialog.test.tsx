import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { DeleteEnvironmentDialog } from './DeleteEnvironmentDialog'

function stubLists(apps: { name: string; environment_id?: string }[]) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL) =>
      Promise.resolve(
        new Response(
          JSON.stringify((input as string).includes('/apps') ? apps : []),
        ),
      ),
    ),
  )
}

describe('DeleteEnvironmentDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('names the apps that use the environment before deleting', async () => {
    stubLists([
      { name: 'web', environment_id: 'e1' },
      { name: 'other', environment_id: 'e2' },
    ])
    renderWithQueryI18n(
      <DeleteEnvironmentDialog id="e1" name="staging" projectId="p1" />,
    )
    await userEvent.click(
      screen.getByRole('button', { name: /delete staging/i }),
    )
    const note = await screen.findByText(/shared variables and secrets/)
    expect(note).toHaveTextContent('web')
    expect(note).not.toHaveTextContent('other')
  })
})

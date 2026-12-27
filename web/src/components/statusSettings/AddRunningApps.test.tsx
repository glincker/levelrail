import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderWithQuery } from '@/test/renderWithQuery'
import { AddRunningApps } from './AddRunningApps'

describe('AddRunningApps', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('names the apps and posts nothing before the confirm', async () => {
    const posted = vi.fn()
    vi.stubGlobal(
      'fetch',
      vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
        if (init?.method === 'POST') posted()
        return Promise.resolve(
          Response.json(
            (input as string).endsWith('/components')
              ? []
              : [{ name: 'billing', status: { variant: 'success' } }],
          ),
        )
      }),
    )
    renderWithQuery(<AddRunningApps />)
    await userEvent.click(
      await screen.findByRole('button', { name: 'Add all running apps (1)' }),
    )
    expect(await screen.findByText(/billing/)).toBeInTheDocument()
    expect(posted).not.toHaveBeenCalled()
  })
})

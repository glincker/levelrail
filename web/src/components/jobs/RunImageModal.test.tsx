import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { RunImageModal } from './RunImageModal'

vi.mock('../sandbox/SandboxRunner', () => ({
  SandboxRunner: ({ defaultCommand }: { defaultCommand: string }) => (
    <form
      onSubmit={(e) => {
        e.preventDefault()
      }}
    >
      <output>{defaultCommand}</output>
      <button type="submit">run in box</button>
    </form>
  ),
}))

afterEach(() => vi.unstubAllGlobals())

describe('RunImageModal sandbox try', () => {
  it('opens over the form without starting the job', async () => {
    const user = userEvent.setup()
    const methods: string[] = []
    vi.stubGlobal(
      'fetch',
      vi.fn((path: string, init?: RequestInit) => {
        methods.push(init?.method ?? 'GET')
        const body =
          path === '/api/v1/sandbox/accounts'
            ? { accounts: [{ id: 'a1', name: 'main' }] }
            : []
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    const onClose = vi.fn()
    renderWithQueryI18n(
      <RunImageModal
        projectId="p1"
        projectName="shop"
        onClose={onClose}
        onStarted={vi.fn()}
      />,
    )
    await user.type(screen.getByLabelText('Image'), 'alpine:3')
    await user.click(
      await screen.findByRole('button', { name: /try in a sandbox/i }),
    )
    expect(
      await screen.findByText('docker run --rm alpine:3'),
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'run in box' }))
    await user.keyboard('{Escape}')
    await waitFor(() => {
      expect(
        screen.queryByText('docker run --rm alpine:3'),
      ).not.toBeInTheDocument()
    })
    expect(screen.getByLabelText('Image')).toHaveValue('alpine:3')
    expect(onClose).not.toHaveBeenCalled()
    expect(methods).not.toContain('POST')
  })
})

import '@/test/allI18n'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ExecPanel } from './ExecPanel'
import { createTestQueryClient } from '@/test/testQueryClient'

function renderPanel(execEnabled?: boolean) {
  const queryClient = createTestQueryClient()
  render(
    <QueryClientProvider client={queryClient}>
      <ExecPanel name="demo-app" execEnabled={execEnabled} />
    </QueryClientProvider>,
  )
}

describe('ExecPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.restoreAllMocks()
  })

  it('pre-fills the command field so a first-time operator never faces a blank required input', () => {
    renderPanel()
    expect(screen.getByDisplayValue('ls -la /app')).toBeInTheDocument()
  })

  it('fills the command field when a quick-pick suggestion is clicked', async () => {
    const user = userEvent.setup()
    renderPanel()

    await user.click(
      screen.getByRole('button', { name: 'Environment variables' }),
    )

    expect(screen.getByDisplayValue('env')).toBeInTheDocument()
  })

  it('replaces the command field on each subsequent quick-pick click', async () => {
    const user = userEvent.setup()
    renderPanel()

    await user.click(screen.getByRole('button', { name: 'Running processes' }))
    await user.click(screen.getByRole('button', { name: 'Disk usage' }))

    expect(screen.getByDisplayValue('df -h')).toBeInTheDocument()
    expect(screen.queryByDisplayValue('ps aux')).not.toBeInTheDocument()
  })

  it('shows a disabled explanation instead of the command form when exec access is off', () => {
    renderPanel(false)

    expect(
      screen.getByText(/Shell\/exec access is disabled for this app/),
    ).toBeInTheDocument()
    expect(screen.queryByLabelText('Command')).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Run' }),
    ).not.toBeInTheDocument()
  })

  it.each([
    ['mysql -e"show databases"', 'mysql', ['-eshow databases']],
    ['printf [%s] --name="a b"', 'printf', ['[%s]', '--name=a b']],
    ['sh -c "ls | wc -l"', 'sh', ['-c', 'ls | wc -l']],
    ["echo it's fine", 'echo', ["it's", 'fine']],
  ])('splits %s', async (line, command, args) => {
    const fetchMock = vi.fn<typeof fetch>(() =>
      Promise.resolve(
        new Response(JSON.stringify({ exit_code: 0, stdout: '', stderr: '' })),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderPanel()

    const input = screen.getByLabelText('Command')
    await user.clear(input)
    await user.type(input, line.replace(/[[{]/g, '$&$&'))
    await user.click(screen.getByRole('button', { name: 'Run' }))

    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
    })
    expect(JSON.parse(fetchMock.mock.calls[0]?.[1]?.body as string)).toEqual({
      command,
      args,
    })
  })
})

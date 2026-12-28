import { QueryClientProvider } from '@tanstack/react-query'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { CommonI18n } from '../test/commonI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { RegisterForm } from './RegisterForm'

vi.mock('../hooks/useBrand', () => ({
  useBrand: () => ({ BinaryName: 'levelrail', CLIBinaryName: 'levelrail-cli' }),
}))
vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useNavigate: () => vi.fn(),
}))

const registered: unknown[] = []

function mockFetch(registerStatus = 200) {
  vi.stubGlobal(
    'fetch',
    vi.fn((input: RequestInfo | URL, init?: RequestInit) => {
      const url = input instanceof Request ? input.url : String(input)
      const isRegister = url.endsWith('/auth/register')
      if (isRegister) registered.push(JSON.parse(init?.body as string))
      return Promise.resolve(
        new Response(
          JSON.stringify(
            registerStatus === 200 ? { username: 'admin' } : { error: 'no' },
          ),
          { status: isRegister ? registerStatus : 200 },
        ),
      )
    }),
  )
}

function renderForm(token?: string) {
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <CommonI18n>
        <RegisterForm onSwitchToSignIn={vi.fn()} initialSetupToken={token} />
      </CommonI18n>
    </QueryClientProvider>,
  )
  return userEvent.setup()
}

describe('RegisterForm', () => {
  beforeEach(() => {
    registered.length = 0
    mockFetch()
  })
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('takes the token out of a pasted setup link and moves on', async () => {
    const user = renderForm()
    // setFocus of the form library moves focus on a timer.
    await waitFor(() => {
      expect(screen.getByLabelText('Setup token')).toHaveFocus()
    })
    await user.paste('https://box.example/login#setup=tok1')
    expect(screen.getByText('From your setup link')).toBeInTheDocument()
    await waitFor(() => {
      expect(screen.getByLabelText('Password')).toHaveFocus()
    })
  })

  it('walks fields with Enter and sends the generated password', async () => {
    const user = renderForm()
    await waitFor(() => {
      expect(screen.getByLabelText('Setup token')).toHaveFocus()
    })
    await user.keyboard('tok2{Enter}')
    const password = screen.getByLabelText('Password')
    await waitFor(() => {
      expect(password).toHaveFocus()
    })
    await user.click(
      screen.getByRole('button', { name: 'Generate a strong password' }),
    )
    expect(password).toHaveAttribute('type', 'text')
    const value = (password as HTMLInputElement).value
    expect(screen.getByLabelText('Confirm password')).toHaveValue(value)
    await user.click(
      screen.getByRole('button', { name: 'Create admin account' }),
    )
    await waitFor(() => {
      expect(registered).toHaveLength(1)
    })
    expect(JSON.stringify(registered[0])).toContain('tok2')
    expect(JSON.stringify(registered[0])).toContain(JSON.stringify(value))
    expect(password).toHaveAttribute('type', 'password')
  })

  it('names a bad username and a mismatch while typing, and sends neither mismatch', async () => {
    const user = renderForm('tok3')
    const username = screen.getByLabelText('Username')
    await user.type(username, ' two')
    expect(
      screen.getByText('No spaces or hidden characters'),
    ).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'admin' }))
    expect(username).toHaveValue('admin')
    await user.type(screen.getByLabelText('Password'), 'long enough 1')
    const confirm = screen.getByLabelText('Confirm password')
    await user.type(confirm, 'long')
    expect(screen.queryByText('Passwords do not match')).toBeNull()
    await user.type(confirm, 'x{Enter}')
    expect(screen.getByText('Passwords do not match')).toBeInTheDocument()
    expect(registered).toHaveLength(0)
  })

  it('opens the token field again when the server refuses the link token', async () => {
    mockFetch(403)
    const user = renderForm('stale')
    await user.type(screen.getByLabelText('Password'), 'long enough 1')
    await user.type(
      screen.getByLabelText('Confirm password'),
      'long enough 1{Enter}',
    )
    const token = await screen.findByLabelText('Setup token')
    expect(token).toHaveValue('stale')
    await waitFor(() => {
      expect(token).toHaveFocus()
    })
    expect(token).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByRole('button', { expanded: true })).toBeInTheDocument()
  })
})

import { act, fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import commonEn from '../locales/en/common.json'
import signInEn from '../locales/en/signIn.json'
import { NO_CODE_HINT_DELAY_MS } from '../lib/signInTimings'

const navigate = vi.fn()
vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useNavigate: () => navigate,
    useRouter: () => ({ navigate: vi.fn() }),
  }
})
vi.mock('../hooks/useBrand', () => ({
  useBrand: () => ({ BinaryName: 'testbin' }),
}))

import { CodeLoginForm } from './CodeLoginForm'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['signIn', 'common'],
  defaultNS: 'signIn',
  resources: { en: { signIn: signInEn, common: commonEn } },
  interpolation: { escapeValue: false },
})

function stubFetch(redeem: { status: number; body: unknown }) {
  const calls: { key: string; body: string }[] = []
  vi.stubGlobal(
    'fetch',
    vi.fn((input: string, init?: RequestInit) => {
      const key = `${init?.method ?? 'GET'} ${input}`
      calls.push({ key, body: typeof init?.body === 'string' ? init.body : '' })
      const res = key.endsWith('/login-code/redeem')
        ? redeem
        : { status: 202, body: { message: 'Generic message', expires_in: 600 } }
      return Promise.resolve(
        new Response(JSON.stringify(res.body), {
          status: res.status,
          headers: { 'Content-Type': 'application/json' },
        }),
      )
    }),
  )
  return calls
}

const onApproval = vi.fn()

function renderForm() {
  const client = new QueryClient()
  return render(
    <QueryClientProvider client={client}>
      <I18nextProvider i18n={testI18n}>
        <CodeLoginForm
          username="dev@example.com"
          onUsernameChange={vi.fn()}
          onBack={vi.fn()}
          onApproval={onApproval}
          onUseTerminal={vi.fn()}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
}

async function sendAndEnter(code: string) {
  fireEvent.click(screen.getByRole('button', { name: 'Send code' }))
  expect(await screen.findByText('Generic message')).toBeInTheDocument()
  fireEvent.change(screen.getByLabelText('Code'), { target: { value: code } })
}

beforeEach(() => {
  navigate.mockReset()
})
afterEach(() => {
  vi.unstubAllGlobals()
})

describe('CodeLoginForm', () => {
  it('signs in after a valid code', async () => {
    const calls = stubFetch({
      status: 200,
      body: { username: 'dev@example.com' },
    })
    renderForm()
    await sendAndEnter('abcd-ef12')
    await waitFor(() => expect(navigate).toHaveBeenCalled())
    expect(calls.map((c) => c.key)).toEqual([
      'POST /api/v1/auth/login-code/request',
      'POST /api/v1/auth/login-code/redeem',
    ])
    expect(calls[1]?.body).toContain('ABCD-EF12')
  })

  it('normalises a pasted code and shows the expiry in a live region', async () => {
    const calls = stubFetch({
      status: 200,
      body: { username: 'dev@example.com' },
    })
    renderForm()
    fireEvent.click(screen.getByRole('button', { name: 'Send code' }))
    expect(await screen.findByText('Generic message')).toBeInTheDocument()
    const status = screen.getByRole('status')
    expect(status).toHaveAttribute('aria-live', 'polite')
    expect(status).toHaveTextContent('Code expires in 10:00')
    const input = screen.getByLabelText('Code')
    expect(input).toHaveAttribute('autocomplete', 'one-time-code')
    fireEvent.change(input, { target: { value: ' ab cd-ef 12 ' } })
    expect(input).toHaveValue('ABCD-EF12')
    await waitFor(() => expect(navigate).toHaveBeenCalled())
    expect(calls[1]?.body).toContain('ABCD-EF12')
  })

  it('shows eight cells and replaces partial input with one pasted email code', async () => {
    const calls = stubFetch({
      status: 200,
      body: { username: 'dev@example.com' },
    })
    renderForm()
    fireEvent.click(screen.getByRole('button', { name: 'Send code' }))
    const input = await screen.findByLabelText('Code')
    expect(
      input.parentElement?.querySelectorAll('[data-code-cell]'),
    ).toHaveLength(8)
    fireEvent.change(input, { target: { value: 'AX' } })
    const paste = (text: string) =>
      fireEvent.paste(input, { clipboardData: { getData: () => text } })
    paste('Your code')
    expect(input).toHaveValue('AX')
    paste('ABCD-1234 or DEFG-5678')
    expect(input).toHaveValue('AX')
    expect(calls).toHaveLength(1)
    paste('Your code: abcd-1234.')
    expect(input).toHaveValue('ABCD-1234')
    await waitFor(() => expect(calls).toHaveLength(2))
    expect(calls[1]?.body).toContain('ABCD-1234')
  })

  it('does not submit an incomplete code', async () => {
    const calls = stubFetch({
      status: 200,
      body: { username: 'dev@example.com' },
    })
    renderForm()
    fireEvent.click(screen.getByRole('button', { name: 'Send code' }))
    expect(await screen.findByText('Generic message')).toBeInTheDocument()
    fireEvent.change(screen.getByLabelText('Code'), {
      target: { value: 'ABC' },
    })
    expect(screen.getByRole('button', { name: 'Sign in' })).toBeDisabled()
    expect(calls).toHaveLength(1)
  })

  it('shows the server error for a wrong code and does not navigate', async () => {
    stubFetch({ status: 401, body: { error: 'invalid or expired code' } })
    renderForm()
    await sendAndEnter('WRONG123')
    expect(
      await screen.findByText('invalid or expired code'),
    ).toBeInTheDocument()
    expect(navigate).not.toHaveBeenCalled()
  })

  it('hands a new browser to the approval screen', async () => {
    const held = {
      approval_required: true,
      approval_id: 'la_code_1',
      approval_expires_at: '2030-01-01T00:00:00Z',
      approval_match: 42,
    }
    stubFetch({ status: 200, body: held })
    renderForm()
    await sendAndEnter('ABCDEF12')
    await waitFor(() => expect(onApproval).toHaveBeenCalledWith(held))
    expect(navigate).not.toHaveBeenCalled()
  })

  it('asks for the second factor when the account has TOTP', async () => {
    stubFetch({ status: 200, body: { mfa_required: true, mfa_token: 'm1' } })
    renderForm()
    await sendAndEnter('ABCDEF12')
    await waitFor(() =>
      expect(screen.queryByLabelText('Code')).not.toBeInTheDocument(),
    )
    expect(navigate).not.toHaveBeenCalled()
  })
})

describe('CodeLoginForm autofill attributes', () => {
  it('labels the username and code fields for password managers', async () => {
    stubFetch({ status: 200, body: {} })
    renderForm()
    const username = screen.getByLabelText('Username or email')
    expect(username).toHaveAttribute('name', 'username')
    expect(username).toHaveAttribute('autocomplete', 'username')
    expect(username).toHaveAttribute('spellcheck', 'false')
    await sendAndEnter('ABCDE-FGHJK')
    const code = screen.getByLabelText('Code')
    expect(code).toHaveAttribute('name', 'code')
    expect(code).toHaveAttribute('autocomplete', 'one-time-code')
  })
})

describe('CodeLoginForm no-code hint', () => {
  it('offers a next step only after the wait, the same for any username', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    try {
      stubFetch({ status: 200, body: {} })
      renderForm()
      fireEvent.click(screen.getByRole('button', { name: 'Send code' }))
      expect(await screen.findByText('Generic message')).toBeInTheDocument()
      expect(screen.queryByText(/No code\?/)).not.toBeInTheDocument()
      act(() => {
        vi.advanceTimersByTime(NO_CODE_HINT_DELAY_MS)
      })
      expect(screen.getByText(/No code\?/)).toBeInTheDocument()
    } finally {
      vi.useRealTimers()
    }
  })
})

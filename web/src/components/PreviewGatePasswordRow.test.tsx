import { act, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import previewsEn from '../locales/en/previews.json'
import { PreviewGatePasswordRow } from './PreviewGatePasswordRow'
import { revealPreviewGatePassword } from '../queries/previewPolicy'
import type { PreviewPolicy } from '../types/previewEnvironment'
import type { Ability } from '../types/token'

const toastAdd = vi.hoisted(() => vi.fn())
const granted = vi.hoisted(() => ({ abilities: [] as string[] }))

vi.mock('@/components/ui/toast', () => ({
  toast: { add: toastAdd },
}))
vi.mock('../hooks/useAbilities', () => ({
  useAbilities: () => ({
    role: null,
    can: (a: Ability) => granted.abilities.includes(a),
  }),
}))
vi.mock('./env/StepUpDialog', () => ({
  StepUpDialog: ({
    scope,
    onVerified,
  }: {
    scope: unknown
    onVerified: () => void
  }) =>
    scope ? (
      <button type="button" onClick={onVerified}>
        verify step up
      </button>
    ) : null,
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['previews', 'envEditor'],
  defaultNS: 'previews',
  resources: { en: { previews: previewsEn } },
  interpolation: { escapeValue: false },
})

const policy = {
  gate_basic_auth: true,
  gate_username: 'preview',
  gate_password_set: true,
  gate_generated: true,
} as PreviewPolicy

function res(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

let queryClient: QueryClient

function renderRow(p: PreviewPolicy = policy) {
  queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  return render(
    <I18nextProvider i18n={i18n}>
      <QueryClientProvider client={queryClient}>
        <PreviewGatePasswordRow appName="web" policy={p} />
      </QueryClientProvider>
    </I18nextProvider>,
  )
}

const revealBody = {
  username: 'preview',
  password: 'dev-preview-xxxx',
  generated: true,
  hide_after_seconds: 5,
}

describe('PreviewGatePasswordRow', () => {
  beforeEach(() => {
    toastAdd.mockClear()
    granted.abilities = ['read', 'read:sensitive', 'write:sensitive']
  })
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.useRealTimers()
  })

  it('reveals masked, shows, copies and hides, leaving nothing in the caches', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(res(revealBody))),
    )
    const user = userEvent.setup()
    renderRow()
    expect(screen.getByText('Generated')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Reveal' }))
    const field = await screen.findByLabelText('Password')
    expect(field).toHaveAttribute('type', 'password')
    expect(field).toHaveValue('dev-preview-xxxx')
    await user.click(screen.getByRole('button', { name: 'Show' }))
    expect(field).toHaveAttribute('type', 'text')
    await user.click(screen.getByRole('button', { name: 'Copy' }))
    await waitFor(async () => {
      expect(await navigator.clipboard.readText()).toBe('dev-preview-xxxx')
    })
    await user.click(screen.getByRole('button', { name: 'Hide' }))
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument()
    expect(queryClient.getMutationCache().getAll()).toHaveLength(0)
    expect(JSON.stringify(queryClient.getQueryCache().getAll())).not.toContain(
      'dev-preview-xxxx',
    )
  })

  it('hides the value on its own after the server window', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(res(revealBody))),
    )
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime })
    renderRow()
    await user.click(screen.getByRole('button', { name: 'Reveal' }))
    await screen.findByLabelText('Password')
    act(() => {
      vi.advanceTimersByTime(5100)
    })
    expect(screen.queryByLabelText('Password')).not.toBeInTheDocument()
  })

  it('asks for a step up and retries the reveal once verified', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValueOnce(
        res({ error: 'step up', code: 'step_up_required' }, 403),
      )
      .mockResolvedValueOnce(res(revealBody))
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderRow()
    await user.click(screen.getByRole('button', { name: 'Reveal' }))
    await user.click(
      await screen.findByRole('button', { name: 'verify step up' }),
    )
    expect(await screen.findByLabelText('Password')).toHaveValue(
      'dev-preview-xxxx',
    )
    expect(fetchMock).toHaveBeenCalledTimes(2)
  })

  it('confirms a rotation and reports previews updated plus failures', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(
        res({
          rotated: true,
          previews_updated: 2,
          failed_domains: ['a.dev'],
          kept_domains: ['own.dev'],
        }),
      ),
    )
    vi.stubGlobal('fetch', fetchMock)
    const user = userEvent.setup()
    renderRow()
    await user.click(screen.getByRole('button', { name: 'Rotate' }))
    await user.click(
      await screen
        .findByRole('button', { name: /^Rotate$/, hidden: false })
        .then(
          (b) => b,
          () =>
            screen.getAllByRole('button', { name: 'Rotate' })[1] as HTMLElement,
        ),
    )
    await waitFor(() => {
      expect(toastAdd).toHaveBeenCalledWith(
        expect.objectContaining({ title: 'Previews updated: 2' }),
      )
    })
    expect(await screen.findByText('Not updated: a.dev')).toBeInTheDocument()
    expect(screen.getByText(/were not changed: own\.dev/)).toBeInTheDocument()
  })

  it('shows an operator set password with no reveal or rotate', () => {
    renderRow({ ...policy, gate_generated: false })
    expect(screen.getByText('Custom password set')).toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Reveal' }),
    ).not.toBeInTheDocument()
    expect(
      screen.queryByRole('button', { name: 'Rotate' }),
    ).not.toBeInTheDocument()
  })

  it('keeps a viewer read only with the reason on hover', () => {
    granted.abilities = ['read']
    renderRow()
    const reveal = screen.getByRole('button', { name: 'Reveal' })
    expect(reveal).toBeDisabled()
    expect(reveal).toHaveAttribute(
      'title',
      'Needs the read sensitive ability to reveal.',
    )
    expect(screen.getByRole('button', { name: 'Rotate' })).toBeDisabled()
  })

  it('tolerates a reveal answer with missing fields', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(res({}))),
    )
    await expect(revealPreviewGatePassword('web')).resolves.toEqual({
      username: '',
      password: '',
      hideAfterSeconds: 0,
    })
  })
})

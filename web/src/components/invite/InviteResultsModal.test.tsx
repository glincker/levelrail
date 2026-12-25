import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { InviteResultsModal } from './InviteResultsModal'
import accessEn from '../../locales/en/access.json'
import { toast } from '@/components/ui/toast'
import { createTestQueryClient } from '@/test/testQueryClient'

type Block = (args: { next: { pathname: string } }) => boolean
const blocker: { block?: Block; disabled?: boolean } = {}

vi.mock('@tanstack/react-router', async (original) => ({
  ...(await original<typeof import('@tanstack/react-router')>()),
  useBlocker: (opts: { shouldBlockFn: Block; disabled: boolean }) => {
    blocker.block = opts.shouldBlockFn
    blocker.disabled = opts.disabled
  },
}))

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['access'],
  defaultNS: 'access',
  resources: { en: { access: accessEn } },
  interpolation: { escapeValue: false },
})

afterEach(() => {
  vi.unstubAllGlobals()
  // The clipboard rejection of one test must not reach the next.
  vi.restoreAllMocks()
})

function renderModal(onClose = vi.fn(), onCreated = vi.fn()) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string, init?: RequestInit) => {
      const body = url.endsWith('/email/status')
        ? { configured: false }
        : { id: '1', link: '/accept-invite#token=t' }
      return Promise.resolve({
        ok: true,
        status: init?.method === 'POST' ? 201 : 200,
        headers: new Headers(),
        json: () => Promise.resolve(body),
      } as unknown as Response)
    }),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <I18nextProvider i18n={testI18n}>
        <InviteResultsModal
          batch={{
            role: 'viewer',
            send: ['a@x.io'],
            members: ['m@x.io'],
            invited: [],
            rejected: [{ line: 2, text: 'nope' }],
          }}
          onClose={onClose}
          onCreated={onCreated}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return { onClose, onCreated }
}

describe('InviteResultsModal', () => {
  it('warns before closing with uncopied links', async () => {
    const user = userEvent.setup()
    const { onClose, onCreated } = renderModal()
    expect(await screen.findByText(/#token=t/)).toBeInTheDocument()
    expect(onCreated).toHaveBeenCalledTimes(1)
    expect(screen.getByText('Already a member')).toBeInTheDocument()
    expect(screen.getByText('Line 2 not sent: nope')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Close results' }))
    expect(onClose).not.toHaveBeenCalled()
    expect(screen.getByRole('alert')).toHaveTextContent('shown only once')
    await user.click(screen.getByRole('button', { name: 'Close anyway' }))
    expect(onClose).toHaveBeenCalled()
  })

  it('keeps links out of toasts when copying fails', async () => {
    const add = vi.spyOn(toast, 'add')
    const user = userEvent.setup()
    vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValue(
      new Error('denied'),
    )
    renderModal()
    await screen.findByText(/#token=t/)
    await user.click(screen.getByRole('button', { name: 'Copy all links' }))
    await user.click(
      screen.getByRole('button', { name: 'Copy link for a@x.io' }),
    )
    expect(await screen.findByRole('alert')).toHaveTextContent('Could not copy')
    expect(add).toHaveBeenCalledTimes(2)
    for (const [shown] of add.mock.calls) {
      expect(shown.description).toBeUndefined()
      expect(JSON.stringify(shown.title)).not.toContain('#token=')
    }
    add.mockRestore()
  })

  it('blocks leaving while links are uncopied, but lets sign in through', async () => {
    const user = userEvent.setup()
    renderModal()
    await screen.findByText(/#token=t/)
    expect(blocker.disabled).toBe(false)
    expect(blocker.block?.({ next: { pathname: '/login' } })).toBe(false)
    await user.click(screen.getByRole('button', { name: 'Copy all links' }))
    await waitFor(() => {
      expect(blocker.disabled).toBe(true)
    })
  })
})

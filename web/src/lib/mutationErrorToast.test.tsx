import { act, cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import {
  MutationCache,
  QueryClient,
  QueryClientProvider,
  useMutation,
} from '@tanstack/react-query'
import { useState } from 'react'
import { afterEach, beforeAll, describe, expect, it, vi } from 'vitest'
import { toast } from '@/components/ui/toast'
import i18n from '../i18n'
import { inlineErrorMeta, type InlineErrorOptions } from './inlineError'
import { ApiError } from './apiError'
import { toastMutationError } from './mutationErrorToast'

// Spy on the real manager so its error signal still runs.
const toastAdd = vi.spyOn(toast, 'add')

function fail(): Promise<void> {
  return Promise.reject(new Error('boom'))
}

function InlineErrorForm() {
  const save = useMutation({ meta: { errorToast: false }, mutationFn: fail })
  return (
    <div>
      <button type="button" onClick={() => save.mutate()}>
        save
      </button>
      {save.isError ? <p role="alert">{save.error.message}</p> : null}
    </div>
  )
}

function ToastOnlyForm() {
  const save = useMutation({ mutationFn: fail })
  return (
    <button type="button" onClick={() => save.mutate()}>
      save
    </button>
  )
}

// Stands in for a shared hook such as useUpdateApp(name, opts).
function useSharedSave(opts?: InlineErrorOptions) {
  return useMutation({ meta: inlineErrorMeta(opts), mutationFn: fail })
}

function SharedSaveForm({ inline }: { inline: boolean }) {
  const save = useSharedSave(inline ? { inlineError: true } : undefined)
  return (
    <div>
      <button type="button" onClick={() => save.mutate()}>
        save
      </button>
      {save.isError ? <p role="alert">{save.error.message}</p> : null}
    </div>
  )
}

function renderWith(node: React.ReactNode) {
  const client = new QueryClient({
    mutationCache: new MutationCache({
      onError: (error, _v, _c, mutation) => toastMutationError(error, mutation),
    }),
  })
  render(<QueryClientProvider client={client}>{node}</QueryClientProvider>)
}

describe('default mutation error toast', () => {
  beforeAll(async () => {
    await i18n.changeLanguage('en')
    await i18n.loadNamespaces('common')
  })

  afterEach(() => {
    cleanup()
    toastAdd.mockClear()
  })

  it('is skipped when the mutation shows its error inline', async () => {
    renderWith(<InlineErrorForm />)
    await userEvent.click(screen.getByRole('button', { name: 'save' }))
    await screen.findByRole('alert')
    expect(toastAdd).not.toHaveBeenCalled()
  })

  it('still fires for a mutation with no onError and no opt-out', async () => {
    renderWith(<ToastOnlyForm />)
    await userEvent.click(screen.getByRole('button', { name: 'save' }))
    await waitFor(() => expect(toastAdd).toHaveBeenCalledTimes(1))
  })

  it('a shared hook used with inlineError suppresses the toast', async () => {
    renderWith(<SharedSaveForm inline />)
    await userEvent.click(screen.getByRole('button', { name: 'save' }))
    await screen.findByRole('alert')
    expect(toastAdd).not.toHaveBeenCalled()
  })

  it('a shared hook used without the option still toasts', async () => {
    renderWith(<SharedSaveForm inline={false} />)
    await userEvent.click(screen.getByRole('button', { name: 'save' }))
    await waitFor(() => expect(toastAdd).toHaveBeenCalledTimes(1))
  })

  it('uses the friendly title and next step', async () => {
    const client = new QueryClient({
      mutationCache: new MutationCache({
        onError: (error, _v, _c, m) => toastMutationError(error, m),
      }),
    })
    function Form() {
      const save = useMutation({
        mutationFn: () => Promise.reject(new ApiError(429, 'slow')),
      })
      return (
        <button type="button" onClick={() => save.mutate()}>
          save
        </button>
      )
    }
    render(
      <QueryClientProvider client={client}>
        <Form />
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'save' }))
    await waitFor(() => expect(toastAdd).toHaveBeenCalledTimes(1))
    const arg = toastAdd.mock.calls[0]?.[0] as { title: string }
    expect(arg.title).toBe('Too many requests')
  })

  function CallerForm({
    label,
    perCall,
  }: {
    label: string
    perCall: 'toast' | 'state' | 'catch' | 'none'
  }) {
    const save = useMutation({ mutationFn: fail })
    const [message, setMessage] = useState('')
    const own = () => toast.add({ title: label, type: 'error' })
    function run() {
      if (perCall === 'catch') void save.mutateAsync().catch(own)
      else if (perCall === 'toast') save.mutate(undefined, { onError: own })
      else if (perCall === 'state')
        save.mutate(undefined, { onError: (e) => setMessage(e.message) })
      else save.mutate()
    }
    return (
      <div>
        <button type="button" onClick={run}>
          {label}
        </button>
        {message ? <p role="alert">{message}</p> : null}
      </div>
    )
  }

  function renderCached(node: React.ReactNode) {
    const cache: MutationCache = new MutationCache({
      onError: (error, _v, _c, m) => toastMutationError(error, m, cache),
    })
    const client = new QueryClient({ mutationCache: cache })
    render(<QueryClientProvider client={client}>{node}</QueryClientProvider>)
  }

  function settle() {
    return new Promise((resolve) => setTimeout(resolve, 30))
  }

  it.each(['toast', 'catch', 'state', 'none'] as const)(
    'shows one popup when the caller handles it by %s',
    async (perCall) => {
      renderCached(<CallerForm label="save" perCall={perCall} />)
      await userEvent.click(screen.getByRole('button', { name: 'save' }))
      await settle()
      expect(toastAdd).toHaveBeenCalledTimes(1)
    },
  )

  it.each(['toast', 'none'] as const)(
    'keeps one popup for each of two failed actions (second: %s)',
    async (second) => {
      renderCached(
        <>
          <CallerForm label="first" perCall="none" />
          <CallerForm label="second" perCall={second} />
        </>,
      )
      act(() => {
        screen.getByRole('button', { name: 'first' }).click()
        screen.getByRole('button', { name: 'second' }).click()
      })
      await settle()
      expect(toastAdd).toHaveBeenCalledTimes(2)
    },
  )

  it('stays silent for a 401', () => {
    toastMutationError(new ApiError(401, 'no'), {
      options: {},
      meta: undefined,
    } as never)
    expect(toastAdd).not.toHaveBeenCalled()
  })
})

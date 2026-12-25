import { act, renderHook, waitFor } from '@testing-library/react'
import {
  QueryClient,
  QueryClientProvider,
  useMutation,
} from '@tanstack/react-query'
import type { ReactNode } from 'react'
import { expect, it } from 'vitest'
import { useExtensionInstalls } from './extensionInstalls'

it('keeps the last attempt per extension and ignores other requests', async () => {
  const client = new QueryClient()
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  )
  let fail = true
  const { result } = renderHook(
    () => ({
      installs: useExtensionInstalls(),
      run: useMutation<void, Error, Record<string, unknown>>({
        mutationFn: () =>
          fail ? Promise.reject(new Error('no space')) : Promise.resolve(),
      }),
    }),
    { wrapper },
  )
  const input = { source_id: 's', id: 'mail', digest: 'd', abilities: [] }
  await act(async () => {
    await result.current.run.mutateAsync({ name: 'x' }).catch(() => undefined)
    await result.current.run.mutateAsync(input).catch(() => undefined)
  })
  await waitFor(() =>
    expect(result.current.installs).toEqual([
      { id: 'mail', status: 'error', error: 'no space' },
    ]),
  )
  fail = false
  await act(async () => {
    await result.current.run.mutateAsync(input)
  })
  await waitFor(() =>
    expect(result.current.installs).toEqual([
      { id: 'mail', status: 'success', error: undefined },
    ]),
  )
})

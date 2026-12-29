import { createElement, type ReactNode } from 'react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { act, renderHook, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { usePasswordForm } from './usePasswordForm'

afterEach(() => vi.unstubAllGlobals())

describe('usePasswordForm', () => {
  it('drops the server error once a field is edited', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response('{"error":"current password is incorrect"}', {
            status: 401,
          }),
        ),
      ),
    )
    const client = new QueryClient()
    const wrapper = ({ children }: { children: ReactNode }) =>
      createElement(QueryClientProvider, { client }, children)
    const { result } = renderHook(() => usePasswordForm(true, vi.fn()), {
      wrapper,
    })
    act(() => {
      result.current.form.setValue('currentPassword', 'old-password-value')
      result.current.form.setValue('newPassword', 'new-password-value')
      result.current.form.setValue('confirmPassword', 'new-password-value')
    })
    act(() => result.current.onSubmit({ preventDefault: () => {} } as never))
    await waitFor(() => expect(result.current.error).not.toBeNull())
    act(() => result.current.form.setValue('confirmPassword', 'different'))
    await waitFor(() => expect(result.current.error).toBeNull())
  })
})

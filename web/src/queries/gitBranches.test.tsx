import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { renderHook, waitFor } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { usePrefillDefaultBranch } from './gitBranches'

const URL_A = 'https://github.com/acme/web.git'

function render(ref: string, setRef: (branch: string) => void) {
  const client = new QueryClient()
  const wrapper = ({ children }: { children: ReactNode }) => (
    <QueryClientProvider client={client}>{children}</QueryClientProvider>
  )
  return renderHook(
    (props: { ref: string }) => {
      usePrefillDefaultBranch({
        enabled: true,
        repoUrl: URL_A,
        ref: props.ref,
        setRef,
      })
    },
    { wrapper, initialProps: { ref } },
  )
}

function stubBranches() {
  const fetchMock = vi.fn(() =>
    Promise.resolve(
      new Response(
        JSON.stringify({ branches: ['master'], default_branch: 'master' }),
      ),
    ),
  )
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

describe('usePrefillDefaultBranch', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('fills an empty branch once', async () => {
    stubBranches()
    const setRef = vi.fn()
    const view = render('', setRef)
    await waitFor(
      () => {
        expect(setRef).toHaveBeenCalledWith('master')
      },
      { timeout: 2000 },
    )
    view.rerender({ ref: '' })
    expect(setRef).toHaveBeenCalledTimes(1)
  })

  it('never overwrites a typed branch', async () => {
    const fetchMock = stubBranches()
    const setRef = vi.fn()
    render('release', setRef)
    await waitFor(
      () => {
        expect(fetchMock).toHaveBeenCalled()
      },
      { timeout: 2000 },
    )
    expect(setRef).not.toHaveBeenCalled()
  })
})

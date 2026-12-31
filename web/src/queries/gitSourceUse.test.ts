import { createElement, type ReactNode } from 'react'
import { renderHook, waitFor } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { createTestQueryClient } from '@/test/testQueryClient'
import { appsByRepo, repoIdentity, useDeployedRepos } from './gitSourceUse'

describe('repoIdentity', () => {
  it.each([
    'https://GitHub.com/acme/web',
    'https://github.com/acme/web.git',
    'https://github.com/acme/web.git/',
    'https://user@github.com/acme/web/',
    'git@github.com:acme/web.git',
    'ssh://git@github.com:22/acme/web',
  ])('reads %s as one repository', (url) => {
    expect(repoIdentity(url)).toBe('github.com/acme/web')
  })

  it('keeps different repositories apart', () => {
    expect(repoIdentity('https://github.com/acme/web-2')).not.toBe(
      repoIdentity('https://github.com/acme/web'),
    )
    expect(repoIdentity('https://gitlab.com/acme/web')).not.toBe(
      repoIdentity('https://github.com/acme/web'),
    )
  })

  it('lists every app built from one repository', () => {
    const found = appsByRepo([
      {
        service_name: 'api',
        repo_url: 'git@github.com:acme/web.git',
        branch: 'main',
      },
      {
        service_name: 'worker',
        repo_url: 'https://github.com/acme/web',
        branch: 'main',
      },
    ])
    expect(found.get('github.com/acme/web')).toEqual(['api', 'worker'])
  })
})

describe('useDeployedRepos', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('stays empty when the call fails', async () => {
    const fetchMock = vi.fn(() =>
      Promise.resolve(new Response('{"error":"no"}', { status: 500 })),
    )
    vi.stubGlobal('fetch', fetchMock)
    const client = createTestQueryClient()
    const { result } = renderHook(() => useDeployedRepos(), {
      wrapper: ({ children }: { children: ReactNode }) =>
        createElement(QueryClientProvider, { client }, children),
    })
    await waitFor(() => {
      expect(fetchMock).toHaveBeenCalled()
      expect(client.isFetching()).toBe(0)
    })
    expect(result.current.size).toBe(0)
  })
})

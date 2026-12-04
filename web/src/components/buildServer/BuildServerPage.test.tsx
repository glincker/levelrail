import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { suggestRepoName } from '../../lib/ciRepoName'
import { BuildServerPage } from './BuildServerPage'

afterEach(() => vi.unstubAllGlobals())

describe('build server page', () => {
  it('explains that no hosted app is needed when nothing is connected', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() => Promise.resolve(new Response('[]', { status: 200 }))),
    )
    render(
      <QueryClientProvider client={new QueryClient()}>
        <BuildServerPage />
      </QueryClientProvider>,
    )
    expect(await screen.findByText(/You do not need a hosted app/)).toBeTruthy()
    expect(screen.getByRole('button', { name: /Add repository/ })).toBeTruthy()
  })

  it('suggests a name from the clone URL', () => {
    expect(suggestRepoName('https://example.com/acme/My_Repo.git/')).toBe(
      'my-repo',
    )
    expect(suggestRepoName('git@example.com:acme/api.git')).toBe('api')
    expect(suggestRepoName('')).toBe('')
  })
})

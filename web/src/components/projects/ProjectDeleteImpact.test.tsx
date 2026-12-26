// @vitest-environment jsdom
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { I18nextProvider } from 'react-i18next'
import i18n from '../../i18n'
import { ProjectDeleteImpact } from './ProjectDeleteImpact'

afterEach(() => {
  cleanup()
  vi.unstubAllGlobals()
})

describe('ProjectDeleteImpact', () => {
  it('names environments, variables and the resources that stay', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn((url: string) => {
        const body = url.endsWith('/environments')
          ? [{ id: 'e1', name: 'staging' }]
          : url.endsWith('/env')
            ? { A: '1', B: '2' }
            : url.startsWith('/api/v1/apps')
              ? [{ name: 'web', project_id: 'p1' }]
              : []
        return Promise.resolve(new Response(JSON.stringify(body)))
      }),
    )
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <ProjectDeleteImpact id="p1" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    expect(
      await screen.findByText('Environments removed: staging'),
    ).toBeTruthy()
    expect(screen.getByText('Shared variables removed: 2')).toBeTruthy()
    expect(screen.getByText('Kept running without a project: web')).toBeTruthy()
  })
})

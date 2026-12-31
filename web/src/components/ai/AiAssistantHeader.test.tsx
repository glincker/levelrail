import type { ComponentType, ReactNode } from 'react'
import { screen, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { Route } from '../../routes/settings/ai-assistant'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

vi.mock('@/components/shell/PageTemplate', () => ({
  PageTemplate: ({ status }: { status?: ReactNode }) => <div>{status}</div>,
}))
vi.mock('./AiAssistantSettings', () => ({ AiAssistantSettings: () => null }))

describe('AI assistant header', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('does not claim not configured when the provider read fails', async () => {
    const fetcher = vi.fn(() =>
      Promise.resolve(new Response('{}', { status: 500 })),
    )
    vi.stubGlobal('fetch', fetcher)
    const Page = Route.options.component as ComponentType
    renderWithQueryI18n(<Page />)

    await waitFor(() => {
      expect(fetcher).toHaveBeenCalled()
    })
    await new Promise((resolve) => setTimeout(resolve, 50))
    expect(screen.queryByText('Not configured')).not.toBeInTheDocument()
  })
})

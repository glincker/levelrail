import { screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { TemplateDeployFixes } from './TemplateDeployFixes'

describe('TemplateDeployFixes', () => {
  afterEach(() => vi.unstubAllGlobals())

  it('restarts the failed service and links diagnosis', async () => {
    const fetchMock = vi.fn<
      (url: string, init?: RequestInit) => Promise<Response>
    >(() => Promise.resolve(new Response(JSON.stringify({ name: 's-db' }))))
    vi.stubGlobal('fetch', fetchMock)
    await renderInRouter(
      <TemplateDeployFixes name="s-db" onNavigate={() => {}} />,
    )
    expect(screen.getByRole('link', { name: 'Diagnose' })).toHaveAttribute(
      'href',
      '/apps/s-db/overview',
    )
    await userEvent.click(screen.getByRole('button', { name: 'Restart' }))
    expect(await screen.findByText('Restart requested')).toBeInTheDocument()
    expect(fetchMock.mock.calls[0]?.[0]).toBe('/api/v1/apps/s-db/restart')
  })
})

import { screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { PipelineWebhookDeliveries } from './PipelineWebhookDeliveries'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

vi.mock('@tanstack/react-router', () => ({
  Link: ({
    children,
    params,
  }: {
    children: ReactNode
    params: { runId: string }
  }) => <a href={`#${params.runId}`}>{children}</a>,
}))

afterEach(() => {
  vi.unstubAllGlobals()
})

const delivery = {
  received_at: '2026-10-16T10:00:00Z',
  status_code: 202,
  body_bytes: 2,
  replayable: false,
}

describe('PipelineWebhookDeliveries', () => {
  it('links only the deliveries that started a run', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve({
          ok: true,
          status: 200,
          json: () =>
            Promise.resolve([
              { ...delivery, id: 'd1', outcome: 'started', run_id: 'run-9' },
              { ...delivery, id: 'd2', outcome: 'skipped' },
            ]),
        }),
      ),
    )
    renderWithQueryI18n(<PipelineWebhookDeliveries app="web" name="ci" />)
    const links = await screen.findAllByRole('link', { name: 'View run' })
    expect(links).toHaveLength(1)
    expect(links[0]).toHaveAttribute('href', '#run-9')
  })
})

import { afterEach, describe, expect, it, vi } from 'vitest'
import { screen } from '@testing-library/react'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { AgentReportCard } from './AgentReportCard'

afterEach(() => {
  vi.restoreAllMocks()
})

describe('AgentReportCard', () => {
  it('lists each agent with what it touched', async () => {
    vi.spyOn(globalThis, 'fetch').mockResolvedValue(
      new Response(
        JSON.stringify({
          days: 7,
          truncated: false,
          agents: [
            {
              agent: 'bot',
              changes: 3,
              held: 1,
              refused: 0,
              failed: 0,
              undone: 1,
              targets: ['app/web'],
            },
          ],
        }),
        { status: 200, headers: { 'Content-Type': 'application/json' } },
      ),
    )
    renderWithQueryI18n(<AgentReportCard />)
    expect(await screen.findByText('bot')).toBeVisible()
    expect(screen.getByText('app/web')).toBeVisible()
  })
})

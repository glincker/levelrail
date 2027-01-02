import { render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { FirstAnswerStatus } from './FirstAnswerStatus'

function renderWith(answer: object) {
  vi.stubGlobal(
    'fetch',
    vi.fn(() => Promise.resolve(new Response(JSON.stringify(answer)))),
  )
  render(
    <QueryClientProvider client={createTestQueryClient()}>
      <AllI18n>
        <FirstAnswerStatus name="web" since="2026-12-31T10:00:00Z" />
      </AllI18n>
    </QueryClientProvider>,
  )
}

describe('FirstAnswerStatus', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('shows the path and seconds once the app answers', async () => {
    renderWith({ status: 'answered', path: '/login', took_ms: 42000 })
    expect(
      await screen.findByText('Answering at /login after 42s'),
    ).toBeInTheDocument()
  })

  it('stops after the limit and names the reason', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    renderWith({
      status: 'not_checked',
      path: '/',
      detail: 'no running container',
    })
    await vi.advanceTimersByTimeAsync(5 * 60_000)
    expect(
      await screen.findByText('No answer yet: no running container'),
    ).toBeInTheDocument()
  })
})

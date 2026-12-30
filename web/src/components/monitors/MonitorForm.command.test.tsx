import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import type { Monitor } from '../../types/monitor'
import { MonitorForm } from './MonitorForm'

const NAME = 'Copy as command'

function open(monitor?: Monitor) {
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <MonitorForm monitor={monitor} onDone={vi.fn()} />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('MonitorForm command', () => {
  beforeEach(() => {
    vi.stubGlobal('fetch', () => Promise.resolve(new Response('[]')))
  })
  afterEach(() => vi.unstubAllGlobals())

  it('shows the command once the form would submit', async () => {
    open()
    const button = screen.getByRole('button', { name: NAME })
    expect(button).toHaveProperty('disabled', true)
    fireEvent.change(document.querySelector('#monitor-url') as Element, {
      target: { value: 'https://example.com' },
    })
    fireEvent.click(button)
    expect(
      await screen.findByText(/monitors create .*--url https:\/\/example\.com/),
    ).toBeTruthy()
  })

  it('has no command button in edit mode', () => {
    open({
      id: 'm1',
      name: 'web',
      kind: 'http',
      url: 'https://example.com',
      interval_seconds: 60,
      timeout_ms: 5000,
    } as Monitor)
    expect(screen.queryByRole('button', { name: NAME })).toBeNull()
  })
})

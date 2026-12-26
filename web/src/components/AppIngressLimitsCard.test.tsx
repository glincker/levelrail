import { afterEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import '../i18n'
import { AppIngressLimitsCard } from './AppIngressLimitsCard'

const MIB = 1024 * 1024

function renderCard(hint: Record<string, unknown>) {
  vi.stubGlobal(
    'fetch',
    vi.fn((url: string) =>
      Promise.resolve(
        new Response(
          JSON.stringify(
            url.endsWith('/upload-hint')
              ? hint
              : { max_body_bytes: 10 * MIB, instance_max_body_bytes: 10 * MIB },
          ),
        ),
      ),
    ),
  )
  const client = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  })
  render(
    <QueryClientProvider client={client}>
      <AppIngressLimitsCard appName="web" />
    </QueryClientProvider>,
  )
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('AppIngressLimitsCard upload hint', () => {
  it('shows refused uploads and prefills the raised limit', async () => {
    renderCard({
      count: 14,
      truncated: false,
      window_seconds: 86400,
      limit_bytes: 10 * MIB,
      suggested_bytes: 16 * MIB,
    })
    expect(
      await screen.findByText(
        'Uploads over 10 MiB were refused 14 times in the last 24 hours.',
      ),
    ).toBeTruthy()
    fireEvent.click(
      screen.getByRole('button', { name: 'Raise limit to 16 MiB' }),
    )
    expect(screen.getByRole<HTMLInputElement>('textbox').value).toBe('16')
  })

  it('stays quiet when nothing was refused', async () => {
    renderCard({
      count: 0,
      truncated: false,
      window_seconds: 86400,
      limit_bytes: 10 * MIB,
      suggested_bytes: 0,
    })
    await screen.findByRole('textbox')
    expect(screen.queryByRole('status')).toBeNull()
  })
})

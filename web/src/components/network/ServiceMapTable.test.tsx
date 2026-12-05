import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { parseServiceMapSearch } from '../../types/serviceMap'
import { ServiceMapTable } from './ServiceMapTable'
import '../../i18n'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: ReactNode }) => <a href="#">{children}</a>,
}))

describe('ServiceMapTable', () => {
  it('flags truncation and never labels an unknown edge healthy', async () => {
    render(
      <ServiceMapTable
        map={{
          window_seconds: 3600,
          span_limit: 100,
          truncated: true,
          edges: [
            {
              from: 'web',
              to: 'api',
              calls: 2,
              errors: 0,
              error_share: 0,
              p95_ms: 12,
              state: 'unknown',
            },
          ],
        }}
      />,
    )
    expect(await screen.findByText('Unknown')).toBeTruthy()
    expect(screen.getByRole('alert').textContent).toContain('100')
    expect(screen.queryByText('No errors seen')).toBeNull()
  })

  it('keeps only a known non default window in the URL', () => {
    expect(parseServiceMapSearch({ window: '6h' })).toEqual({ window: '6h' })
    expect(parseServiceMapSearch({ window: '1h' })).toEqual({})
    expect(parseServiceMapSearch({ window: '99d' })).toEqual({})
  })
})

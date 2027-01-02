import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import '@/i18n'
import { ResourcePicker } from './ResourcePicker'

vi.mock('@/components/ApiErrorAlert', () => ({
  ApiErrorAlert: () => null,
}))

const failed = vi.hoisted(() => ({
  data: undefined,
  error: new Error('boom'),
  isError: true,
  isPending: false,
  isLoading: false,
  isSuccess: false,
  refetch: vi.fn(),
}))

vi.mock('@tanstack/react-query', () => ({ useQuery: () => failed }))

describe('ResourcePicker', () => {
  it('does not report no match when the check failed', async () => {
    render(
      <ResourcePicker
        idPrefix="t"
        resources={{
          projects: [],
          environments: [],
          apps: [],
          databases: [],
          static_sites: [],
        }}
        value={[{ kind: 'all' }]}
        onChange={vi.fn()}
      />,
    )
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeTruthy()
  })
})

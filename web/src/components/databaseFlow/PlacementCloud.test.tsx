import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import '@/i18n'
import { PlacementCloud } from './PlacementCloud'

vi.mock('@/components/ApiErrorAlert', () => ({
  ApiErrorAlert: () => null,
}))

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: React.ReactNode }) => <a>{children}</a>,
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

vi.mock('../../queries/nodeProvision', () => ({
  useNodeProviders: () => failed,
  useNodeProviderRegions: () => failed,
  useNodeProviderSizes: () => failed,
}))

describe('PlacementCloud', () => {
  it('offers a retry when providers fail to load', async () => {
    render(<PlacementCloud />)
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeTruthy()
  })
})

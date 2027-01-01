import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import '@/i18n'
import { QuickDatabaseFields } from './QuickDatabaseFields'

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

vi.mock('../queries/databaseEngines', () => ({
  useDatabaseEnginesOptional: () => failed,
}))

describe('QuickDatabaseFields', () => {
  it('offers a retry when engines fail to load', async () => {
    render(
      <QuickDatabaseFields
        engine="postgres"
        name=""
        problem={null}
        onEngineChange={vi.fn()}
        onNameChange={vi.fn()}
      />,
    )
    expect(await screen.findByRole('button', { name: 'Retry' })).toBeTruthy()
  })
})

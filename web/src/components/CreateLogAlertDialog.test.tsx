import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { CreateLogAlertDialog } from './CreateLogAlertDialog'

vi.mock('../queries/logSearchAll', () => ({
  useCreateAlertRuleAcross: () => ({
    mutate: vi.fn(),
    isPending: false,
    data: undefined,
    error: new Error('across refused'),
  }),
}))

describe('CreateLogAlertDialog', () => {
  it('shows why the whole across request failed', () => {
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <CreateLogAlertDialog
            apps={['web']}
            open
            onOpenChange={vi.fn()}
            defaults={{ query: 'boom' }}
          />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(screen.getByRole('alert')).toHaveTextContent('across refused')
  })
})

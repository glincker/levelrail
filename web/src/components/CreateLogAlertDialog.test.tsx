import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { CreateLogAlertDialog } from './CreateLogAlertDialog'

const createRule = vi.fn()

vi.mock('../queries/alerts', () => ({
  useCreateAlertRule: () => ({
    mutate: createRule,
    isPending: false,
    error: null,
  }),
}))
vi.mock('../queries/notificationChannels', () => ({
  useNotificationChannelsOptional: () => ({
    data: [{ id: 'c1', name: 'ops' }],
  }),
}))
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

  it('preselects the only channel', () => {
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <CreateLogAlertDialog
            appName="web"
            open
            onOpenChange={vi.fn()}
            defaults={{ name: 'boom', query: 'boom' }}
          />
        </QueryClientProvider>
      </AllI18n>,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Create alert' }))
    expect(createRule).toHaveBeenCalledWith(
      expect.objectContaining({ channel_id: 'c1' }),
      expect.anything(),
    )
  })
})

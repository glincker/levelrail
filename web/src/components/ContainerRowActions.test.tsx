import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { ContainerRowActions } from './ContainerRowActions'

vi.mock('./ClaimContainerDialog', () => ({
  ClaimContainerDialog: ({ open }: { open: boolean }) =>
    open ? <p>claim dialog</p> : null,
}))

describe('ContainerRowActions', () => {
  it('keeps a container as an app from a visible button', async () => {
    render(
      <AllI18n>
        <QueryClientProvider client={new QueryClient()}>
          <ContainerRowActions name="media" />
        </QueryClientProvider>
      </AllI18n>,
    )
    await userEvent.click(
      screen.getByRole('button', { name: 'Keep media as an app' }),
    )
    expect(screen.getByText('claim dialog')).toBeInTheDocument()
  })
})

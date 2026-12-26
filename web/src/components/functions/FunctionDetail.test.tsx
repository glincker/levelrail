import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { expect, it, vi } from 'vitest'
import { NewSurfacesProviders } from '../../test/NewSurfacesProviders'
import { FunctionDetail } from './FunctionDetail'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children: React.ReactNode }) => <a>{children}</a>,
}))
vi.mock('./FunctionOverviewTab', () => ({ FunctionOverviewTab: () => null }))
vi.mock('./FunctionConsole', () => ({
  FunctionConsole: ({ name }: { name: string }) => <p>console of {name}</p>,
}))
vi.mock('./InvocationsTable', () => ({
  InvocationsTable: ({ name }: { name: string }) => <p>calls of {name}</p>,
}))

it('offers the test console and recent calls in their own tab', async () => {
  const user = userEvent.setup()
  render(
    <NewSurfacesProviders>
      <FunctionDetail name="hello" />
    </NewSurfacesProviders>,
  )
  expect(screen.queryByText('console of hello')).toBeNull()
  await user.click(screen.getByRole('tab', { name: 'Test console' }))
  expect(await screen.findByText('console of hello')).toBeInTheDocument()
  expect(screen.getByText('calls of hello')).toBeInTheDocument()
})

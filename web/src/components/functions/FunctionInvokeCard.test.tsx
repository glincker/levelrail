import { render, screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import { NewSurfacesProviders } from '../../test/NewSurfacesProviders'
import { FunctionInvokeCard } from './FunctionInvokeCard'

it('shows the invoke URL and a curl command, each copyable', () => {
  render(
    <NewSurfacesProviders>
      <FunctionInvokeCard url="https://hello.example.com" />
    </NewSurfacesProviders>,
  )
  expect(screen.getByRole('group', { name: 'Invoke URL' })).toHaveTextContent(
    'https://hello.example.com',
  )
  expect(
    screen.getByRole('group', { name: 'Call it from a terminal' }),
  ).toHaveTextContent("curl -i 'https://hello.example.com'")
  expect(screen.getAllByRole('button', { name: 'Copy' })).toHaveLength(2)
})

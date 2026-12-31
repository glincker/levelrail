import { screen } from '@testing-library/react'
import { expect, it } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { SetupLink } from './SetupLink'

it('links to the setup page in a new tab', () => {
  renderWithQueryI18n(
    <SetupLink to="/databases/new" labelKey="createDatabase" />,
  )
  const link = screen.getByRole('link', { name: 'Create a database' })
  expect(link).toHaveAttribute('href', '/databases/new')
  expect(link).toHaveAttribute('target', '_blank')
})

import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { ResultWarnings } from './ResultWarnings'
import { DatabasesI18n } from '../../test/databasesI18n'

describe('ResultWarnings', () => {
  it('lists each warning in an alert', () => {
    render(
      <DatabasesI18n>
        <ResultWarnings
          warnings={['This read ran as the database superuser.', 'Second']}
        />
      </DatabasesI18n>,
    )
    const alert = screen.getByRole('alert')
    expect(alert).toHaveTextContent('Warnings')
    expect(alert).toHaveTextContent('This read ran as the database superuser.')
    expect(screen.getAllByRole('listitem')).toHaveLength(2)
  })

  it('renders nothing when there are no warnings', () => {
    const { container } = render(
      <DatabasesI18n>
        <ResultWarnings warnings={[]} />
        <ResultWarnings />
      </DatabasesI18n>,
    )
    expect(container).toBeEmptyDOMElement()
    expect(screen.queryByRole('alert')).toBeNull()
  })
})

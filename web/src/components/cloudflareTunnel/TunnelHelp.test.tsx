import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { HelpRow } from './TunnelHelp'

describe('HelpRow', () => {
  it('is a button that reports its open state and follows defaultOpen', () => {
    renderWithQueryI18n(
      <>
        <HelpRow title="Closed topic">body one</HelpRow>
        <HelpRow title="Open topic" defaultOpen>
          body two
        </HelpRow>
      </>,
    )
    expect(
      screen.getByRole('button', { name: 'Closed topic' }),
    ).toHaveAttribute('aria-expanded', 'false')
    expect(screen.getByRole('button', { name: 'Open topic' })).toHaveAttribute(
      'aria-expanded',
      'true',
    )
    expect(screen.getByText('body two')).toBeVisible()
  })
})

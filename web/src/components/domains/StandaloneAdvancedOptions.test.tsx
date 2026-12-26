import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { DEFAULT_ADVANCED } from '../../lib/standaloneDomain'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { StandaloneAdvancedOptions } from './StandaloneAdvancedOptions'

describe('StandaloneAdvancedOptions', () => {
  it('shows the current TLS and proxy values while closed', () => {
    renderWithQueryI18n(
      <StandaloneAdvancedOptions
        value={DEFAULT_ADVANCED}
        urlTarget={false}
        onChange={() => {}}
      />,
    )
    const trigger = screen.getByRole('button', { name: /Advanced options/ })
    expect(trigger).toHaveAttribute('aria-expanded', 'false')
    expect(trigger).toHaveTextContent('TLS: Off')
    expect(trigger).toHaveTextContent("Host header: Keep the visitor's host")
  })
})

import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { StackSettingsCard } from './StackSettingsCard'
import { renderWithProviders, stack } from './stacksTestUtils'

describe('StackSettingsCard', () => {
  it('lets the warn or lock control wrap on a narrow screen', () => {
    renderWithProviders(<StackSettingsCard stack={stack()} isRoot={false} />)
    const hint = screen.getByText(/drift/i, { selector: 'div.text-sm' })
    expect(hint.parentElement?.parentElement?.className).toContain('flex-wrap')
  })
})

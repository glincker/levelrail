import { describe, expect, it } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AllI18n } from '@/test/allI18n'
import { PageHeader, type HeaderAction } from './PageHeader'

const ACTIONS: HeaderAction[] = Array.from({ length: 5 }, (_, i) => ({
  id: `a${i}`,
  label: `Action ${i}`,
  onSelect: () => undefined,
}))

describe('PageHeader secondary actions', () => {
  it('folds five actions into the overflow menu below md', async () => {
    render(
      <AllI18n>
        <PageHeader title="Things" secondaryActions={ACTIONS} />
      </AllI18n>,
    )
    // Inline buttons are hidden below md; the 44 px menu trigger takes over.
    const inline = screen.getByTestId('header-inline-actions')
    expect(inline.className).toContain('max-md:hidden')
    const trigger = screen.getByRole('button', { name: 'More header controls' })
    expect(trigger.className).toContain('md:hidden')
    expect(trigger.className).toContain('min-h-11')
    expect(trigger.className).toContain('min-w-11')
    await userEvent.click(trigger)
    for (const a of ACTIONS) {
      expect(
        await screen.findByRole('menuitem', { name: a.label }),
      ).toBeTruthy()
    }
  })
})

import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { AddFilterMenu } from './AddFilterMenu'
import { EMPTY_FILTERS } from '../../lib/deploymentFilters'
import { AllI18n } from '@/test/allI18n'

describe('time presets', () => {
  it('filters to deploys started in the last 7 days and closes', async () => {
    const onSince = vi.fn()
    const onOpenChange = vi.fn()
    render(
      <AddFilterMenu
        filters={EMPTY_FILTERS}
        facets={{ app: [], environment: [], branch: [], author: [] }}
        open
        onOpenChange={onOpenChange}
        onToggle={vi.fn()}
        onSince={onSince}
      />,
      { wrapper: AllI18n },
    )
    const before = Date.now()
    await userEvent.click(
      await screen.findByRole('menuitem', { name: 'Last 7 days' }),
    )
    const since = Date.parse(String(onSince.mock.calls[0]?.[0]))
    const week = 7 * 24 * 60 * 60 * 1000
    expect(since).toBeGreaterThanOrEqual(before - week)
    expect(since).toBeLessThanOrEqual(Date.now() - week)
    expect(onOpenChange).toHaveBeenCalledWith(false)
  })
})

describe('filter menu keyboard use', () => {
  it('moves with arrows and keeps focus across drill in and back', async () => {
    render(
      <AddFilterMenu
        filters={EMPTY_FILTERS}
        facets={{ app: [], environment: [], branch: [], author: [] }}
        open
        onOpenChange={vi.fn()}
        onToggle={vi.fn()}
        onSince={vi.fn()}
      />,
      { wrapper: AllI18n },
    )
    const first = (await screen.findAllByRole('menuitem'))[0] as HTMLElement
    first.focus()
    await userEvent.keyboard('{ArrowDown}{ArrowDown}')
    const status = screen.getAllByRole('menuitem')[2] as HTMLElement
    expect(status).toHaveFocus()
    await userEvent.keyboard('{Enter}')
    expect(document.activeElement).not.toBe(document.body)
    await userEvent.keyboard('{Enter}')
    expect(screen.getAllByRole('menuitem')[2]).toHaveFocus()
  })
})

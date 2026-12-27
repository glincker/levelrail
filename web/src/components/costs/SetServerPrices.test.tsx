import { fireEvent, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '../../test/renderWithQuery'
import { SetServerPrices } from './SetServerPrices'

const settings = vi.hoisted((): { data: unknown } => ({ data: undefined }))
vi.mock('../../queries/usage', () => ({
  useUsageSettings: () => ({ data: settings.data }),
}))
vi.mock('../usage/UsageSettingsDialog', () => ({
  UsageSettingsDialog: () => <div role="dialog">prices</div>,
}))

describe('SetServerPrices', () => {
  it('stays hidden when prices cannot be read', () => {
    settings.data = undefined
    renderWithQueryI18n(<SetServerPrices />)
    expect(screen.queryByRole('button')).toBeNull()
  })

  it('opens the price form', () => {
    settings.data = {}
    renderWithQueryI18n(<SetServerPrices />)
    fireEvent.click(screen.getByRole('button', { name: 'Set prices' }))
    expect(screen.getByRole('dialog')).toBeTruthy()
  })
})

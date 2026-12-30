import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { OverviewShortcutsHelp } from './OverviewShortcutsHelp'
import { OVERVIEW_SHORTCUTS } from './useOverviewHotkeys'

vi.mock('react-i18next', async (load) => ({
  ...(await load<typeof import('react-i18next')>()),
  useTranslation: () => ({ t: (key: string) => key }),
}))

describe('OverviewShortcutsHelp', () => {
  it('lists every key the hook handles', async () => {
    render(<OverviewShortcutsHelp />)
    fireEvent.click(screen.getByRole('button', { name: 'keyboardShortcuts' }))
    for (const s of OVERVIEW_SHORTCUTS) {
      expect(
        await screen.findByText(`shortcutsSheet.${s.labelKey}`),
      ).toBeTruthy()
    }
  })
})

import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import type { SyncState } from '@/lib/appearanceSync'
import { AllI18n } from '../../test/allI18n'
import { oversizedFile, unreadableFile } from '../../test/badFiles'
import { AppearanceSyncRow } from './AppearanceSyncRow'

const importValue = vi.hoisted(() => vi.fn())
vi.mock('@/queries/appearanceSync', () => ({
  appearanceSync: { importValue, setEnabled: vi.fn() },
  useAppearanceSyncState: (): SyncState => ({
    status: 'idle',
    syncedAt: null,
    enabled: false,
    available: 'yes',
  }),
}))

describe('AppearanceSyncRow', () => {
  it('imports nothing and says why a file was not loaded', async () => {
    render(
      <AllI18n>
        <AppearanceSyncRow />
      </AllI18n>,
    )
    for (const [file, message] of [
      [oversizedFile('big.json'), 'big.json is too large to read here.'],
      [unreadableFile('gone.json'), 'gone.json could not be read.'],
    ] as const) {
      fireEvent.change(
        screen.getByLabelText('Import appearance from a JSON file'),
        { target: { files: [file] } },
      )
      await screen.findByText(message)
    }
    expect(importValue).not.toHaveBeenCalled()
  })
})

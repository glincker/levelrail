import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import userEvent from '@testing-library/user-event'
import { describe, expect, it } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { oversizedFile, unreadableFile } from '../../test/badFiles'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ImportMonitors } from './ImportMonitors'

describe('ImportMonitors', () => {
  it('says so when a file is too large or cannot be read', async () => {
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ImportMonitors monitors={[]} />
        </QueryClientProvider>
      </AllI18n>,
    )
    await userEvent.click(screen.getByRole('button', { name: 'Import' }))
    for (const file of [
      oversizedFile('big.json'),
      unreadableFile('gone.json'),
    ]) {
      fireEvent.change(screen.getByLabelText('Export file'), {
        target: { files: [file] },
      })
      expect(
        await screen.findByText(/not an Uptime Kuma or UptimeRobot export/),
      ).toBeTruthy()
    }
  })
})

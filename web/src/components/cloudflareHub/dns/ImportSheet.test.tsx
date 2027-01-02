import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { AllI18n } from '../../../test/allI18n'
import { oversizedFile, unreadableFile } from '../../../test/badFiles'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ImportSheet } from './ImportSheet'

describe('ImportSheet', () => {
  it('keeps the zone text and says why a file was not loaded', async () => {
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ImportSheet zone="z1" zoneName="example.com" onClose={() => {}} />
        </QueryClientProvider>
      </AllI18n>,
    )
    const box = screen.getByLabelText('Paste a zone file or JSON')
    fireEvent.change(box, { target: { value: 'kept' } })
    const input = screen.getByLabelText('Choose file')
    for (const [file, message] of [
      [oversizedFile('big.zone'), 'big.zone is too large to read here.'],
      [unreadableFile('gone.zone'), 'gone.zone could not be read.'],
    ] as const) {
      fireEvent.change(input, { target: { files: [file] } })
      await screen.findByText(message)
      expect(box).toHaveValue('kept')
    }
  })
})

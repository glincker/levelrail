import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClientProvider } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { AllI18n } from '../test/allI18n'
import { createTestQueryClient } from '@/test/testQueryClient'
import { ImportFrontDoor } from './ImportFrontDoor'
import { oversizedFile, unreadableFile } from '../test/badFiles'

describe('ImportFrontDoor', () => {
  it('keeps the typed text and says why a file was not loaded', async () => {
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ImportFrontDoor onPlan={() => {}} initialText="kept" />
        </QueryClientProvider>
      </AllI18n>,
    )
    for (const [file, message] of [
      [oversizedFile('big.yaml'), 'That file is larger than 512 KB.'],
      [unreadableFile('gone.yaml'), 'gone.yaml could not be read.'],
    ] as const) {
      fireEvent.change(
        screen.getByLabelText('Upload a compose file or Dockerfile'),
        { target: { files: [file] } },
      )
      await screen.findByText(message)
      expect(screen.getByRole('textbox')).toHaveValue('kept')
    }
  })

  it('starts with the text typed before the plan preview', () => {
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ImportFrontDoor onPlan={() => {}} initialText="nginx:alpine" />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(screen.getByRole<HTMLTextAreaElement>('textbox').value).toBe(
      'nginx:alpine',
    )
  })

  it('shows the submit shortcut hint and links it to the field', () => {
    render(
      <AllI18n>
        <QueryClientProvider client={createTestQueryClient()}>
          <ImportFrontDoor onPlan={() => {}} />
        </QueryClientProvider>
      </AllI18n>,
    )
    expect(screen.getByText(/Press (Ctrl|Cmd)\+Enter to continue/)).toBeTruthy()
    expect(screen.getByRole('textbox').getAttribute('aria-describedby')).toBe(
      'import-front-door-hint',
    )
  })
})

import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { AllI18n } from '@/test/allI18n'
import { describe, expect, it, vi } from 'vitest'
import { pasteInto } from '@/test/pasteInto'
import { RecordDialog } from './RecordDialog'

const caps = {
  proxied: false,
  routing: false,
  health_checks: false,
  apex_cname: false,
}

const name = () => screen.getByLabelText<HTMLInputElement>('Name')

function open() {
  render(
    <AllI18n>
      <QueryClientProvider client={new QueryClient()}>
        <RecordDialog
          zone="z1"
          zoneName="example.com"
          caps={caps}
          onClose={vi.fn()}
        />
      </QueryClientProvider>
    </AllI18n>,
  )
}

describe('RecordDialog paste', () => {
  it('fills from a zone file line and undoes', () => {
    open()
    pasteInto('Paste a record', 'www.example.com. 600 IN CNAME target.net.')
    expect(name().value).toBe('www')
    expect(screen.getByLabelText<HTMLInputElement>(/Target 1/).value).toBe(
      'target.net.',
    )
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(name().value).toBe('')
    expect(screen.getByLabelText(/Address 1/)).toBeTruthy()
  })

  it('says a disallowed type and changes nothing', () => {
    open()
    pasteInto('Paste a record', '@ IN CNAME target.net.')
    expect(screen.getByText(/CNAME on the zone root/)).toBeTruthy()
    expect(screen.getByLabelText(/Address 1/)).toBeTruthy()
  })
})

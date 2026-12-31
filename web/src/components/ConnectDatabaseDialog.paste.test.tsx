import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { pasteInto } from '@/test/pasteInto'
import { ConnectDatabaseDialog } from './ConnectDatabaseDialog'

const idle = () => ({
  mutate: vi.fn(),
  reset: vi.fn(),
  isPending: false,
  isError: false,
  error: null,
})
vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('../queries/externalDatabases', () => ({
  useAdoptExternalDatabase: () => idle(),
  useConnectExternalDatabase: () => idle(),
  useTestExternalDatabase: () => idle(),
  useExternalCandidates: () => ({ data: [] }),
}))

const host = () => screen.getByLabelText<HTMLInputElement>('Host')
const paste = (text: string) => {
  pasteInto('Paste a connection string', text)
}

function open() {
  render(
    <AllI18n>
      <ConnectDatabaseDialog />
    </AllI18n>,
  )
  fireEvent.click(screen.getByRole('button', { name: 'Connect existing' }))
  fireEvent.click(screen.getByText('Enter the connection details'))
}

describe('ConnectDatabaseDialog paste', () => {
  it('fills the fields, keeps the password in its field and undoes', () => {
    open()
    paste('postgres://app:hunter2secret@db.example.com:6000/shop')
    expect(host().value).toBe('db.example.com')
    expect(screen.getByLabelText<HTMLInputElement>('Password').value).toBe(
      'hunter2secret',
    )
    expect(screen.getByText(/Recognized: PostgreSQL/)).toBeTruthy()
    expect(document.body.textContent).not.toContain('hunter2secret')
    const leaked = [...document.querySelectorAll('input')].filter(
      (i) => i.id !== 'ext-password' && i.value.includes('hunter2secret'),
    )
    expect(leaked).toHaveLength(0)
    fireEvent.click(screen.getByRole('button', { name: 'Undo' }))
    expect(host().value).toBe('')
    expect(screen.getByLabelText<HTMLInputElement>('Password').value).toBe('')
  })

  it('changes nothing for unknown text and says why', () => {
    open()
    paste('ftp://u:hunter2secret@h')
    expect(screen.getByText(/not a supported database/)).toBeTruthy()
    expect(host().value).toBe('')
    expect(document.body.textContent).not.toContain('hunter2secret')
  })
})

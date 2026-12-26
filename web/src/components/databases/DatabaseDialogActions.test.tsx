import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { DatabaseDialogActions } from './DatabaseDialogActions'
import { parseDatabaseDialog } from '../../lib/paletteAction'

vi.mock('@tanstack/react-router', () => ({ useNavigate: () => vi.fn() }))
vi.mock('./overview/ConnectAppDialog', () => ({
  ConnectAppDialog: ({ database }: { database: string }) => (
    <div>connect {database}</div>
  ),
}))

describe('DatabaseDialogActions', () => {
  it('opens the connect dialog only for its link', () => {
    const { rerender } = render(
      <DatabaseDialogActions database="pg" dialog={undefined} />,
    )
    expect(screen.queryByText('connect pg')).toBeNull()
    rerender(<DatabaseDialogActions database="pg" dialog="connect-app" />)
    expect(screen.getByText('connect pg')).toBeTruthy()
  })

  it('ignores unknown dialog values', () => {
    expect(parseDatabaseDialog('connect-app')).toBe('connect-app')
    expect(parseDatabaseDialog('delete')).toBeUndefined()
  })
})

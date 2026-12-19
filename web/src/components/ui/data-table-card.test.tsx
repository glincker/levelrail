import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { DataTableCard } from './data-table-card'

describe('DataTableCard', () => {
  it('renders title, chip, actions and the flush body', () => {
    render(
      <DataTableCard
        title="Disks"
        chip={<span>Alert on</span>}
        actions={<button type="button">Add</button>}
      >
        <p>body</p>
      </DataTableCard>,
    )
    expect(screen.getByRole('heading', { name: 'Disks' })).toBeTruthy()
    expect(screen.getByText('Alert on')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Add' })).toBeTruthy()
    expect(screen.getByText('body')).toBeTruthy()
  })
})

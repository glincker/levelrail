import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { Pagination } from './pagination'
import { AllI18n } from '@/test/allI18n'

describe('Pagination', () => {
  it('keeps navigation in range after a result set shrinks', () => {
    const onPageChange = vi.fn()
    render(
      <AllI18n>
        <Pagination page={7} pageCount={3} onPageChange={onPageChange} />
      </AllI18n>,
    )
    expect(screen.getByRole('status')).toHaveTextContent('Page 3 of 3')
    expect(screen.getByRole('button', { name: 'Next page' })).toBeDisabled()
    fireEvent.click(screen.getByRole('button', { name: 'Previous page' }))
    expect(onPageChange).toHaveBeenCalledWith(2)
  })

  it('does not present an impossible page when no results remain', () => {
    render(
      <AllI18n>
        <Pagination page={1} pageCount={0} onPageChange={vi.fn()} />
      </AllI18n>,
    )
    expect(screen.queryByRole('navigation')).toBeNull()
  })
})

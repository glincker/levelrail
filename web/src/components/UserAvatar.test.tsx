import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { UserAvatar } from './UserAvatar'

describe('UserAvatar', () => {
  it('requests the user route lazily and async', () => {
    render(<UserAvatar userId="u-1" name="Ann Lee" />)
    const img = screen.getByRole('img')
    expect(img.getAttribute('src')).toBe('/api/v1/users/u-1/avatar?size=small')
    expect(img.getAttribute('loading')).toBe('lazy')
    expect(img.getAttribute('decoding')).toBe('async')
  })

  it('names the photo version in the URL and asks for the large copy when big', () => {
    render(<UserAvatar userId="u-2" version="abc" size="xl" name="Ann Lee" />)
    expect(screen.getByRole('img').getAttribute('src')).toBe(
      '/api/v1/users/u-2/avatar?v=abc',
    )
  })

  it('falls back to initials on error and remembers the miss', () => {
    const first = render(<UserAvatar userId="u-miss" name="Ann Lee" />)
    fireEvent.error(screen.getByRole('img'))
    expect(screen.getByRole('img').tagName).toBe('SPAN')
    expect(screen.getByText('AL')).toBeTruthy()
    first.unmount()
    const { container } = render(<UserAvatar userId="u-miss" name="Ann Lee" />)
    expect(container.querySelector('img')).toBeNull()
  })

  it('shows initials only when there is no id', () => {
    const { container } = render(<UserAvatar name="Bo" />)
    expect(container.querySelector('img')).toBeNull()
  })
})

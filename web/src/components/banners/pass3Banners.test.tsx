import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { ZonesBanner } from '../dns/ZonesBanner'

vi.mock('@/components/HelpLink', () => ({
  HelpLink: ({ label }: { label: string }) => <a href="/help">{label}</a>,
}))

describe('pass 3 page banners', () => {
  it('shows the DNS hero before any zone exists and compact once zones are listed', () => {
    const { rerender } = render(<ZonesBanner empty helpLabel="DNS guide" />)
    expect(screen.getByTestId('page-banner-full')).toBeTruthy()
    expect(screen.getByText('DNS guide')).toBeTruthy()

    rerender(<ZonesBanner empty={false} helpLabel="DNS guide" />)
    expect(screen.getByTestId('page-banner-compact')).toBeTruthy()
    expect(screen.queryByTestId('page-banner-full')).toBeNull()
  })
})

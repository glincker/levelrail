import { fireEvent, render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import '@/test/allI18n'
import { PageSettings } from './PageDetail'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children }: { children?: ReactNode }) => <a href="/x">{children}</a>,
  useNavigate: () => vi.fn(),
}))
vi.mock('./SiteSettingsForm', () => ({ default: () => null }))
vi.mock('./SiteFormsCard', () => ({ default: () => null }))
vi.mock('./SiteHookCard', () => ({ default: () => null }))
vi.mock('./SiteNotifyCard', () => ({ default: () => null }))
vi.mock('./SitePresetCard', () => ({ default: () => null }))
vi.mock('./SiteCiCard', () => ({ default: () => null }))

describe('PageSettings danger zone', () => {
  it('shows Delete without opening anything', () => {
    const onDelete = vi.fn()
    render(<PageSettings name="site" onDelete={onDelete} />)
    fireEvent.click(screen.getByRole('button', { name: /delete/i }))
    expect(onDelete).toHaveBeenCalled()
  })
})

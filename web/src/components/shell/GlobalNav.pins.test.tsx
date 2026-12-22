import type { AnchorHTMLAttributes, ReactNode } from 'react'
import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import { GlobalNav } from './GlobalNav'
import { SidebarProvider } from '@/components/ui/sidebar'
import { CommonI18n } from '@/test/commonI18n'
import { NAV_PINS_STORAGE_KEY } from '@/lib/navPins'

vi.mock('@tanstack/react-router', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@tanstack/react-router')>()
  return {
    ...actual,
    useRouterState: () => '/apps',
    Link: ({
      children,
      to,
      ...rest
    }: {
      children?: ReactNode
      to?: string
    } & AnchorHTMLAttributes<HTMLAnchorElement>) => (
      <a href={to} {...rest}>
        {children}
      </a>
    ),
  }
})
vi.mock('@/lib/routeAvailability', () => ({
  useRouteAvailable: () => () => true,
}))
vi.mock('./useNavCounts', () => ({ useNavCounts: () => ({}) }))
vi.mock('@/hooks/useExperimental', () => ({
  useExperimentalFeatures: () => [],
}))
vi.mock('./ProjectsNavTree', () => ({ ProjectsNavItem: () => null }))
vi.mock('./GetStartedNavItem', () => ({ GetStartedNavItem: () => null }))

function renderNav() {
  return render(
    <CommonI18n>
      <SidebarProvider>
        <GlobalNav />
      </SidebarProvider>
    </CommonI18n>,
  )
}

describe('GlobalNav pins', () => {
  beforeEach(() => {
    window.localStorage.clear()
    // Desktop width: below 1100 the sidebar is a rail by design.
    window.innerWidth = 1280
    window.matchMedia = vi.fn().mockReturnValue({
      matches: false,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    })
  })

  it('hides the Pinned group when nothing is pinned', () => {
    renderNav()
    expect(screen.queryByText('Pinned')).toBeNull()
    expect(screen.getAllByRole('button', { name: /^Pin / })[0]).toHaveAttribute(
      'aria-pressed',
      'false',
    )
  })

  it('pins and unpins from the same button and persists', async () => {
    const user = userEvent.setup()
    renderNav()
    await user.click(screen.getByRole('button', { name: 'Pin Servers' }))
    expect(screen.getByText('Pinned')).toBeTruthy()
    const pressed = screen.getAllByRole('button', { name: 'Pin Servers' })
    expect(pressed).toHaveLength(2)
    expect(pressed[0]).toHaveAttribute('aria-pressed', 'true')
    expect(window.localStorage.getItem(NAV_PINS_STORAGE_KEY)).toBe('["nodes"]')
    await user.click(pressed[0] as HTMLElement)
    expect(screen.queryByText('Pinned')).toBeNull()
  })

  it('restores stored pins and drops unknown ids', () => {
    window.localStorage.setItem(NAV_PINS_STORAGE_KEY, '["nodes","gone"]')
    renderNav()
    expect(screen.getAllByRole('button', { name: 'Pin Servers' })).toHaveLength(
      2,
    )
  })

  it('opens every section on a short screen, without native tooltips', () => {
    window.innerHeight = 500
    renderNav()
    const headers = screen
      .getAllByRole('button')
      .filter((b) => b.hasAttribute('aria-expanded'))
    expect(headers.length).toBeGreaterThan(3)
    for (const header of headers) {
      expect(header).toHaveAttribute('aria-expanded', 'true')
      expect(header).not.toHaveAttribute('title')
    }
    expect(screen.getByRole('link', { name: 'Servers' })).not.toHaveAttribute(
      'title',
    )
  })

  it('keeps a section the user collapsed closed on the next visit', async () => {
    const user = userEvent.setup()
    const first = renderNav()
    await user.click(screen.getByRole('button', { name: 'Data' }))
    first.unmount()
    renderNav()
    expect(screen.getByRole('button', { name: 'Data' })).toHaveAttribute(
      'aria-expanded',
      'false',
    )
  })
})

import { render, screen } from '@testing-library/react'
import type { ReactNode } from 'react'
import { describe, expect, it, vi } from 'vitest'
import { EmptyNextAction } from './EmptyNextAction'
import { AllI18n } from '@/test/allI18n'

const can = vi.fn<(ability: string) => boolean>()

vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ role: null, can }),
}))

vi.mock('@tanstack/react-router', () => ({
  Link: ({ to, children }: { to: string; children?: ReactNode }) => (
    <a href={to}>{children}</a>
  ),
}))

describe('EmptyNextAction', () => {
  it('links to where the first item is made', () => {
    can.mockReturnValue(true)
    render(<EmptyNextAction next="projects" />, { wrapper: AllI18n })
    expect(screen.getByText('Create a project').closest('a')).toHaveAttribute(
      'href',
      '/projects',
    )
  })

  it('renders nothing without the required ability', () => {
    can.mockImplementation((ability) => ability !== 'root')
    const { container } = render(
      <EmptyNextAction next="nodes" ability="root" />,
    )
    expect(container).toBeEmptyDOMElement()
  })
})

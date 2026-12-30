import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { ApiError } from '../lib/apiError'
import { NodeFullHint } from './NodeFullHint'

vi.mock('@tanstack/react-router', () => ({
  Link: ({ children, to }: { children: React.ReactNode; to: string }) => (
    <a href={to}>{children}</a>
  ),
}))

describe('NodeFullHint', () => {
  it.each(['node_capacity_critical', 'low_disk'])(
    'links to cleanup for %s',
    async (code) => {
      render(<NodeFullHint error={new ApiError(507, 'full', { code })} />, {
        wrapper: AllI18n,
      })
      expect(
        await screen.findByRole('link', { name: 'Free up disk space' }),
      ).toHaveAttribute('href', '/storage')
      expect(
        screen.getByText('Cleanup covers this server only.'),
      ).toBeInTheDocument()
    },
  )

  it('stays out of the way for other errors', () => {
    const { container } = render(
      <NodeFullHint error={new ApiError(409, 'busy')} />,
      { wrapper: AllI18n },
    )
    expect(container).toBeEmptyDOMElement()
  })
})

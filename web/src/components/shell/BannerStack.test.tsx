import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { BannerStack } from './BannerStack'

vi.mock('react-i18next', () => ({
  useTranslation: () => ({
    t: (key: string, o?: { count: number }) =>
      o ? `${String(o.count)} more` : key,
  }),
}))

afterEach(cleanup)

describe('BannerStack', () => {
  it('folds all but the first banner behind a count', async () => {
    render(
      <BannerStack>
        <p>disk</p>
        {null}
        <p>recovery</p>
        <p>sign-in</p>
      </BannerStack>,
    )
    const toggle = screen.getByRole('button', { name: '2 more' })
    expect(toggle).toHaveAttribute('aria-expanded', 'false')
    await userEvent.setup().click(toggle)
    expect(toggle).toHaveAttribute('aria-expanded', 'true')
    expect(toggle).toHaveTextContent('shell.banner.fewer')
  })

  it('has no toggle for a single banner', () => {
    render(
      <BannerStack>
        <p>disk</p>
      </BannerStack>,
    )
    expect(screen.queryByRole('button')).not.toBeInTheDocument()
  })
})

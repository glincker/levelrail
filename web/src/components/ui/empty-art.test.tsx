import { render } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { EmptyArt } from './empty-art'

describe('EmptyArt', () => {
  it('shows the given art as decorative, lazy and sized', () => {
    const { container } = render(<EmptyArt src="/art.webp" />)
    const img = container.querySelector('img')
    expect(img).toHaveAttribute('src', '/art.webp')
    expect(img).toHaveAttribute('alt', '')
    expect(img).toHaveAttribute('loading', 'lazy')
    expect(img).toHaveAttribute('width', '160')
    expect(img).toHaveAttribute('height', '160')
  })
})

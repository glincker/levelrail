import { cleanup, render, waitFor } from '@testing-library/react'
import { afterEach, describe, expect, it } from 'vitest'
import { FALLBACK_ENGINES } from './databaseFlow/logic'
import { BrandTile } from './BrandLogoBadge'

afterEach(cleanup)

describe('engine tiles', () => {
  // The tile is white in both themes, so a dark-mode lightening class hides the mark.
  it.each(FALLBACK_ENGINES.map((e) => e.id))(
    '%s keeps a visible mark on the white tile',
    async (id) => {
      const { container } = render(<BrandTile name={id} label={id} />)
      await waitFor(() => {
        expect(
          container.querySelector('svg') ?? container.textContent,
        ).toBeTruthy()
      })
      const svg = container.querySelector('svg')
      expect(svg?.getAttribute('class') ?? '').not.toMatch(/invert/)
    },
  )
})

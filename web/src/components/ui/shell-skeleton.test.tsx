import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { CommonI18n } from '../../test/commonI18n'
import { PageSpinner } from './page-spinner'
import { RootFallback } from './shell-skeleton'
import { renderWithQuery } from '../../test/renderWithQuery'

function renderIn(node: React.ReactNode) {
  return renderWithQuery(<CommonI18n>{node}</CommonI18n>)
}

describe('loading states', () => {
  it('draws one static splash with no shell silhouette at boot', () => {
    const { container } = renderIn(<RootFallback />)
    expect(container.querySelector('main')).toBeNull()
    expect(screen.getAllByRole('status')).toHaveLength(1)
    expect(screen.getByRole('status').getAttribute('aria-label')).toBeTruthy()
    expect(screen.getByRole('status').getAttribute('aria-busy')).toBe('true')
  })

  it('keeps the in-shell page fallback to the body only', () => {
    const { container } = renderIn(<PageSpinner />)
    expect(container.querySelector('main')).toBeNull()
    expect(screen.getAllByRole('status')).toHaveLength(1)
  })
})

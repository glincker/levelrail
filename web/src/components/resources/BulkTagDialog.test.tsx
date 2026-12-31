import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import resources from '../../locales/en/resources.json'
import { BulkTagDialog } from './BulkTagDialog'

vi.mock('@/queries/resources', () => ({
  useBulkTagResources: () => ({ mutate: vi.fn(), isPending: false }),
}))
vi.mock('@/queries/tags', () => ({ useTags: () => ({ data: [] }) }))

void i18next.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { resources } },
  interpolation: { escapeValue: false },
})

function titleFor(count: number) {
  render(
    <BulkTagDialog
      open
      onOpenChange={vi.fn()}
      action="add"
      selected={Array.from({ length: count }, (_, i) => ({
        kind: 'app' as const,
        name: `app-${i}`,
      }))}
      onDone={vi.fn()}
    />,
  )
  return screen.getByRole('heading').textContent ?? ''
}

describe('BulkTagDialog title', () => {
  it('uses the singular for one resource', () => {
    expect(titleFor(1)).toMatch(/\b1 resource\b/)
  })

  it('uses the plural for several resources', () => {
    expect(titleFor(3)).toMatch(/\b3 resources\b/)
  })
})

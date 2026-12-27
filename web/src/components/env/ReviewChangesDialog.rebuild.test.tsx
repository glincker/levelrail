import { screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ReviewChangesDialog } from './ReviewChangesDialog'

function open(key: string) {
  renderWithQueryI18n(
    <ReviewChangesDialog
      open
      changes={[{ key, type: 'plain', kind: 'added' }]}
      saving={false}
      error={null}
      scanApp="web"
      scanVars={{}}
      onStoreAsSecrets={vi.fn()}
      onConfirm={vi.fn()}
      onOpenChange={vi.fn()}
    />,
  )
}

describe('ReviewChangesDialog rebuild hint', () => {
  it('names build-time keys before saving', () => {
    open('VITE_API_URL')
    expect(screen.getByText(/rebuild.*VITE_API_URL/i)).toBeInTheDocument()
  })

  it('stays quiet for runtime keys', () => {
    open('LOG_LEVEL')
    expect(screen.queryByText(/need a rebuild/i)).toBeNull()
  })
})

import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import '../../i18n'
import { renderWithQuery } from '../../test/renderWithQuery'
import { RestoreWizardDialog } from './RestoreWizardDialog'

describe('RestoreWizardDialog', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('offers Retry, not "no backups", when history fails to load', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(new Response('{"error":"boom"}', { status: 500 })),
      ),
    )
    renderWithQuery(
      <RestoreWizardDialog
        app="web"
        volume="data"
        open
        onOpenChange={vi.fn()}
      />,
    )
    expect(
      await screen.findByRole('button', { name: 'Retry' }),
    ).toBeInTheDocument()
    expect(screen.queryByText(/no succeeded backup/i)).toBeNull()
  })
})

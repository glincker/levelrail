import { screen } from '@testing-library/react'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { ComposePreviewPanel } from './ComposePreviewPanel'
import { renderWithQueryI18n } from '@/test/renderWithQuery'

describe('ComposePreviewPanel', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('shows the source line an error points at', async () => {
    vi.stubGlobal(
      'fetch',
      vi.fn(() =>
        Promise.resolve(
          new Response(
            JSON.stringify({
              valid: false,
              errors: ['compose: parse: yaml: line 3: bad indentation'],
              services: [],
            }),
            { status: 200 },
          ),
        ),
      ),
    )
    renderWithQueryI18n(
      <ComposePreviewPanel
        composeYaml={'services:\n  web:\n   image: nginx'}
        choices={[]}
        onChoicesChange={vi.fn()}
      />,
    )

    expect(await screen.findByText(/image: nginx/)).toBeInTheDocument()
  })
})

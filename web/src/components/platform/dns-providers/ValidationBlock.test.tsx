import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { ValidationBlock } from './ValidationBlock'

describe('ValidationBlock', () => {
  it('shows the outcome, missing scopes and hint', () => {
    renderWithQueryI18n(
      <ValidationBlock
        v={{
          provider: 'cloudflare',
          outcome: 'denied',
          ok: false,
          scopes_found: ['Zone:Read'],
          missing_scopes: ['DNS:Edit'],
          zones_visible: 2,
          zone_names: null,
          write_proven: false,
          fix_hint: 'Add the DNS edit permission.',
          help_key: 'x',
          retryable: false,
        }}
      />,
    )
    expect(screen.getByText('Permission denied')).toBeTruthy()
    expect(screen.getByText('DNS:Edit')).toBeTruthy()
    expect(screen.getByText('2 zones visible')).toBeTruthy()
    expect(screen.getByText('Add the DNS edit permission.')).toBeTruthy()
  })
})

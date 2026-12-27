import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { TemplateFailedBadge } from './TemplateVerifiedBadge'

describe('TemplateFailedBadge', () => {
  it('says the last test failed and carries the reason', () => {
    render(
      <AllI18n>
        <TemplateFailedBadge reason="health check timed out" />
      </AllI18n>,
    )
    expect(
      screen
        .getByText('Last test failed')
        .closest('[title]')
        ?.getAttribute('title'),
    ).toBe('health check timed out')
  })
})

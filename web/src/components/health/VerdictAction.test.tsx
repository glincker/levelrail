import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import type { AppHealthExplain } from '../../types/healthExplain'
import { VerdictCommand } from './VerdictAction'

const explain = {
  next_step: { command: 'apps rollback web' },
} as unknown as AppHealthExplain

describe('VerdictCommand', () => {
  it('shows the command without opening anything', () => {
    const { container } = render(
      <AllI18n>
        <VerdictCommand explain={explain} />
      </AllI18n>,
    )
    expect(container.querySelector('details')).toBeNull()
    expect(container).toHaveTextContent('apps rollback web')
    expect(screen.getByRole('button', { name: /copy/i })).toBeVisible()
  })
})

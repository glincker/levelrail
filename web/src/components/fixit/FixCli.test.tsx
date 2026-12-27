import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { FixCli } from './FixCli'

describe('FixCli', () => {
  it('shows the command and copy button without opening anything', () => {
    render(
      <AllI18n>
        <FixCli steps={[{ command: 'sudo ufw allow 443' }]} />
      </AllI18n>,
    )
    expect(screen.getByText('sudo ufw allow 443')).toBeVisible()
    expect(screen.getByRole('button', { name: /copy/i })).toBeVisible()
  })
})

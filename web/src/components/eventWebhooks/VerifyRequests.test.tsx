import { fireEvent, render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { BrandContext } from '../../lib/brandContext'
import type { Brand } from '../../types/brand'
import { VerifyRequests } from './VerifyRequests'

const brand = { ShortName: 'ACME' } as Brand

describe('VerifyRequests', () => {
  it('names the branded event headers and reads the secret from env', () => {
    render(
      <BrandContext.Provider value={brand}>
        <VerifyRequests kind="event" />
      </BrandContext.Provider>,
    )
    expect(screen.queryByText(/X-Acme-Signature/)).toBeNull()
    fireEvent.click(screen.getByRole('button', { expanded: false }))
    expect(screen.getByRole('group', { name: 'Python' }).textContent).toContain(
      'X-Acme-Signature',
    )
    expect(
      screen.getByRole('group', { name: 'Node.js' }).textContent,
    ).toContain('process.env.WEBHOOK_SECRET')
  })

  it('uses the status page signature format', () => {
    render(<VerifyRequests kind="status" />)
    fireEvent.click(screen.getByRole('button', { expanded: false }))
    expect(screen.getByRole('group', { name: 'Python' }).textContent).toContain(
      '"sha256=" + mac.hexdigest()',
    )
  })
})

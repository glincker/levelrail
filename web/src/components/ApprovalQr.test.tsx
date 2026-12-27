import { describe, expect, it } from 'vitest'
import { approvalDestination } from '../lib/approvalDestination'

describe('approval QR', () => {
  it('links only to the approval page without request data', () => {
    expect(
      approvalDestination(
        'https://panel.example.org/login?approval=sample#private',
      )?.href,
    ).toBe('https://panel.example.org/approve-sign-in')
  })
  it.each([
    'http://panel.example.org',
    'https://localhost:5327',
    'https://127.0.0.1',
    'https://[::1]',
  ])('omits unusable address %s', (origin) => {
    expect(approvalDestination(origin)).toBeNull()
  })
})

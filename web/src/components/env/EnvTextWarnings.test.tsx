import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { EnvTextWarnings } from './EnvTextWarnings'
import '@/test/allI18n'

describe('EnvTextWarnings', () => {
  it('names repeated keys and skipped lines without values', () => {
    render(<EnvTextWarnings text={'A=first\nnot a pair\nA=second'} />)
    const status = screen.getByRole('status')
    expect(status).toHaveTextContent(/line 2/)
    expect(status).toHaveTextContent(/last value wins: A/)
    expect(status).not.toHaveTextContent(/first|second/)
  })

  it('renders nothing for clean text', () => {
    render(<EnvTextWarnings text={'# note\nA=1\nB=2'} />)
    expect(screen.queryByRole('status')).toBeNull()
  })
})

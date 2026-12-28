import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { WebhookAuthField } from './WebhookAuthField'

describe('WebhookAuthField', () => {
  it('is a password input that reports what is typed', async () => {
    const onChange = vi.fn<(value: string) => void>()
    render(
      <AllI18n>
        <WebhookAuthField id="auth" value="" onChange={onChange} />
      </AllI18n>,
    )
    const input = document.querySelector<HTMLInputElement>('#auth')
    expect(input).toHaveAttribute('type', 'password')
    expect(input).toHaveAttribute('autocomplete', 'off')
    await userEvent.type(input as HTMLInputElement, 'k')
    expect(onChange).toHaveBeenCalledWith('k')
  })

  it('shows the error it is given', () => {
    render(
      <AllI18n>
        <WebhookAuthField
          id="auth"
          value=""
          onChange={() => undefined}
          error="bad token"
        />
      </AllI18n>,
    )
    expect(screen.getByText('bad token')).toBeInTheDocument()
  })
})

import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import { EnvVarsForm } from './EnvVarsForm'

describe('EnvVarsForm quick add', () => {
  it('adds a row with only the key filled and hides the chip once present', async () => {
    const user = userEvent.setup()
    render(
      <AllI18n>
        <EnvVarsForm
          title="Env"
          description="desc"
          emptyMessage="none"
          pastePlaceholder="KEY=value"
          values={{}}
          isPending={false}
          onSave={vi.fn()}
        />
      </AllI18n>,
    )
    await user.click(screen.getByRole('button', { name: /NODE_ENV/ }))
    expect(screen.getByDisplayValue('NODE_ENV')).toBeInTheDocument()
    expect(screen.getByLabelText('Variable value')).toHaveValue('')
    expect(
      screen.queryByRole('button', { name: /NODE_ENV/ }),
    ).not.toBeInTheDocument()
  })
})

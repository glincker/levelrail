import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { describe, expect, it, vi } from 'vitest'
import { EnvVarsForm } from './EnvVarsForm'
import '../test/allI18n'

const values = Object.fromEntries(
  Array.from({ length: 10 }, (_, i) => [`VAR_${i}`, `v${i}`]),
)

describe('EnvVarsForm name filter', () => {
  it('hides rows without dropping them from the save', async () => {
    const user = userEvent.setup()
    const onSave = vi.fn()
    render(
      <EnvVarsForm
        title="Shared variables"
        description="desc"
        emptyMessage="none"
        pastePlaceholder="KEY=value"
        values={values}
        isPending={false}
        onSave={onSave}
      />,
    )

    await user.type(screen.getByRole('searchbox'), 'var_7')
    const hidden = screen.getByDisplayValue('VAR_1').closest('[role="group"]')
    expect(hidden).toHaveClass('hidden')
    expect(
      screen.getByDisplayValue('VAR_7').closest('[role="group"]'),
    ).not.toHaveClass('hidden')

    await user.click(screen.getByRole('button', { name: 'Save variables' }))
    expect(onSave.mock.calls[0]?.[0]).toEqual(values)
  })
})

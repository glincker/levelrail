import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { Suspense } from 'react'
import { expect, it, vi } from 'vitest'
import '../i18n'
import { EnvVarsForm } from './EnvVarsForm'

// The schema reads formChecks through i18n.t, so nothing else in the form loads it.
it('explains a bad variable name instead of showing the message key', async () => {
  render(
    <Suspense>
      <EnvVarsForm
        title="Environment variables"
        description="desc"
        emptyMessage="none"
        pastePlaceholder="KEY=value"
        values={{ FOO: 'bar' }}
        isPending={false}
        onSave={vi.fn()}
      />
    </Suspense>,
  )
  const key = await screen.findByDisplayValue('FOO')
  await userEvent.clear(key)
  await userEvent.type(key, 'FOO=bar')
  await userEvent.click(screen.getByRole('button', { name: 'Save variables' }))
  expect(await screen.findAllByText(/only the name here/i)).not.toHaveLength(0)
  expect(screen.queryByText(/envKey\.equals/)).toBeNull()
})

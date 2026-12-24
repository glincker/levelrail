import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { runSharedEnvApply, type AppApply } from '../../lib/sharedEnvApply'
import { fetchSharedEnvUsage } from '../../queries/sharedEnvUsage'
import type { EnvVarsFormProps } from '../EnvVarsForm'
import { SharedEnvVarsEditor } from './SharedEnvVarsEditor'

vi.mock('../../lib/sharedEnvApply', async (original) => ({
  ...(await original<typeof import('../../lib/sharedEnvApply')>()),
  runSharedEnvApply: vi.fn(),
}))

vi.mock('../../queries/sharedEnvUsage', () => ({
  fetchSharedEnvUsage: vi.fn(),
  isSharedEnvInUse: () => false,
  useForceSetSharedEnv: () => ({ isPending: false }),
  useSharedEnvUsage: () => ({}),
}))

vi.mock('../EnvVarsForm', () => ({
  EnvVarsForm: ({ onSave }: Pick<EnvVarsFormProps, 'onSave'>) => (
    <button
      onClick={() => {
        onSave({ KEY: 'new' }, () => {})
      }}
    >
      save
    </button>
  ),
}))

const usage = [{ key: 'KEY', apps: ['api'], hidden_apps: 0 }]

describe('SharedEnvVarsEditor', () => {
  it('holds a new offer until the running restart settles', async () => {
    vi.mocked(fetchSharedEnvUsage).mockResolvedValue(usage)
    let settle: (results: AppApply[]) => void = () => {}
    vi.mocked(runSharedEnvApply).mockImplementation((_apps, onChange) => {
      onChange([{ app: 'api', state: 'restarting' }])
      return new Promise((resolve) => {
        settle = resolve
      })
    })
    render(
      <SharedEnvVarsEditor
        scope="organization"
        id="o1"
        title="Shared variables"
        description="Shared by every app"
        emptyMessage="No variables"
        pastePlaceholder="KEY=value"
        queryKey={['env']}
        values={{ KEY: 'old' }}
        setEnv={{
          isPending: false,
          isError: false,
          error: null,
          mutate: (_vars, options) => {
            options.onSuccess()
          },
          reset: () => {},
        }}
      />,
    )
    fireEvent.click(screen.getByText('save'))
    fireEvent.click(await screen.findByText('sharedApply.restart'))

    fireEvent.click(screen.getByText('save'))
    expect(await screen.findByText('sharedApply.blocked')).toBeInTheDocument()
    expect(screen.getByText('sharedApply.keepOpen')).toBeInTheDocument()
    expect(
      screen.getByRole('button', { name: 'sharedApply.restart' }),
    ).toBeDisabled()

    vi.mocked(fetchSharedEnvUsage).mockRejectedValue(new Error('down'))
    fireEvent.click(screen.getByText('save'))
    expect(
      await screen.findByText('sharedApply.checkFailed'),
    ).toBeInTheDocument()
    expect(screen.getByText('sharedApply.keepOpen')).toBeInTheDocument()

    settle([{ app: 'api', state: 'failed' }])
    await waitFor(() => {
      expect(
        screen.getByRole('button', { name: 'sharedApply.restart' }),
      ).toBeEnabled()
    })
    expect(screen.queryByText('sharedApply.retry')).toBeNull()
  })
})

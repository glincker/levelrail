import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { NewAppI18n } from '../../../test/newAppI18n'
import { nextAnalysis } from '../../../test/newAppFixtures'
import type { DeployOptionsValue } from '../../../lib/deployOptions'
import { DeployOptions } from './DeployOptions'

vi.mock('../../CronPreview', () => ({ CronPreview: () => null }))

describe('DeployOptions', () => {
  it('opens scheduled jobs from a button that shows the count', () => {
    const value = {
      deployOnPush: false,
      previews: false,
      healthPath: '',
      jobs: [{ id: 1, path: '', preset: 'custom', cron: '' }],
    } as unknown as DeployOptionsValue
    render(
      <NewAppI18n>
        <DeployOptions
          analysis={{ ...nextAnalysis, env: [], databases: [] }}
          branch="main"
          value={value}
          onChange={vi.fn()}
        />
      </NewAppI18n>,
    )
    expect(screen.getByRole('button', { name: /\(1\)/ })).toBeInTheDocument()
  })
})

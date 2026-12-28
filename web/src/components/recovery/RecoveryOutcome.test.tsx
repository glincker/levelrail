import { render, screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { AllI18n } from '../../test/allI18n'
import { RecoveryOutcome } from './RecoveryOutcome'

describe('RecoveryOutcome', () => {
  it('keeps unknown apart from recovered and says recovery is unchecked', () => {
    render(
      <AllI18n>
        <RecoveryOutcome
          outcome={{
            final: true,
            recovered: 1,
            not_recovered: 0,
            no_backup: 0,
            unknown: 1,
            nothing_to_recover: 0,
            items: [
              { id: 'database/a', result: 'recovered' },
              {
                id: 'volume/web/data',
                result: 'unknown',
                reason: 'volume_has_data',
              },
            ],
          }}
        />
      </AllI18n>,
    )
    expect(screen.getByText('Backup time not recorded')).toBeInTheDocument()
    expect(
      screen.getByText('The volume already holds files that were not checked'),
    ).toBeInTheDocument()
    expect(screen.getByText(/contents were not checked/)).toBeInTheDocument()
    expect(screen.queryByText(/No backup:/)).not.toBeInTheDocument()
  })
})

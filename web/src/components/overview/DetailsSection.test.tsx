import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import '@/test/allI18n'
import type { AppDetail } from '../../types/appDetail'
import { DetailsSection } from './DetailsSection'

vi.mock('../../queries/nodes', () => ({
  useNodeListOptional: () => ({ data: [] }),
}))

describe('DetailsSection', () => {
  it('shows a state line and a button before opening', () => {
    render(
      <DetailsSection
        app={{ name: 'web' } as AppDetail}
        isStatic
        conditions={[
          {
            Type: 'Ready',
            Status: 'True',
            Reason: '',
            Message: '',
            LastTransitionTime: '',
          },
        ]}
      />,
    )
    expect(screen.getByText('Checks passing: 1 of 1.')).toBeTruthy()
    expect(screen.getByRole('button', { name: 'Show details' })).toBeTruthy()
  })
})

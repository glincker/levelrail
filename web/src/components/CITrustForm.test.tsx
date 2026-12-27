import { render, screen } from '@testing-library/react'
import { describe, expect, it, vi } from 'vitest'
import { AllI18n } from '@/test/allI18n'
import deploys from '../locales/en/deploys.json'
import { CITrustForm } from './CITrustForm'

vi.mock('../hooks/useIsRoot', () => ({ useIsRoot: () => true }))
vi.mock('../queries/ciDeploy', () => ({
  useAddCITrust: () => ({ mutate: vi.fn(), isPending: false }),
}))

const text = deploys.ciDeploy

describe('CITrustForm field names', () => {
  it.each(['gitlab', 'circleci'] as const)('names every %s field', (p) => {
    render(
      <AllI18n>
        <CITrustForm appName="web" provider={p} />
      </AllI18n>,
    )
    const names = [
      text.repositoryLabel[p],
      text.refLabel,
      text.environmentLabel[p],
      p === 'gitlab' ? text.issuerLabel : text.orgIdLabel,
    ]
    for (const name of names) {
      expect(screen.getByRole('textbox', { name })).toBeVisible()
    }
  })
})

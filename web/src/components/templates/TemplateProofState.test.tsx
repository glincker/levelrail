import { screen } from '@testing-library/react'
import { QueryClient } from '@tanstack/react-query'
import { describe, expect, it } from 'vitest'
import { renderInRouter } from '../../test/renderInRouter'
import { serviceTemplatesQueryOptions } from '../../queries/serviceTemplates'
import type { ServiceTemplateListItem } from '../../queries/serviceTemplates'
import { TemplateProofState } from './TemplateVerifiedBadge'

function show(entry: Partial<ServiceTemplateListItem>) {
  const qc = new QueryClient()
  qc.setQueryData(serviceTemplatesQueryOptions().queryKey, [
    { id: 'ghost', ...entry } as ServiceTemplateListItem,
  ])
  return renderInRouter(<TemplateProofState id="ghost" />, qc)
}

describe('TemplateProofState', () => {
  it('dates a proven template', async () => {
    await show({ proof_status: 'proven', proven_on: '2026-12-01' })
    expect(screen.getByText('Verified 2026-12-01')).toBeTruthy()
  })

  it('shows why the last run failed', async () => {
    await show({
      proof_status: 'failed',
      fail_reason: 'health check timed out',
    })
    expect(screen.getByText('Last test failed')).toBeTruthy()
    expect(screen.getByText('health check timed out')).toBeTruthy()
  })

  it('adds nothing without a record', async () => {
    await show({ proof_status: 'none' })
    expect(screen.queryByText(/Verified|Last test failed/)).toBeNull()
  })
})

import { screen } from '@testing-library/react'
import { describe, expect, it } from 'vitest'
import { renderWithQueryI18n } from '@/test/renderWithQuery'
import { TemplateUpgradeConfirm } from './TemplateUpgradeConfirm'

type Props = Parameters<typeof TemplateUpgradeConfirm>[0]

describe('TemplateUpgradeConfirm', () => {
  it('names the locked services before confirming', async () => {
    renderWithQueryI18n(
      <TemplateUpgradeConfirm
        open
        onOpenChange={() => undefined}
        apply={
          { isPending: false, isError: false } as unknown as Props['apply']
        }
        plan={
          {
            risk: 'low',
            services: [{ name: 'web', status: 'changed' }],
            locked_services: ['vpn-db'],
          } as unknown as Props['plan']
        }
      />,
    )
    expect(await screen.findByText(/vpn-db/)).toBeTruthy()
  })
})

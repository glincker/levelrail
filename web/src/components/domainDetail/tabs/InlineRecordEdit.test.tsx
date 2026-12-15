import { fireEvent, render, screen, waitFor } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import InlineRecordEdit from './InlineRecordEdit'
import en from '../../../locales/en/domainDetail.json'
import hub from '../../../locales/en/cloudflareHub.json'

const dryRun = vi.fn()
const saveAsync = vi.fn()
vi.mock('../../../queries/cloudflareDnsEditor', () => ({
  dnsKey: (z: string) => ['dns', z],
  isNotManaged: () => false,
  isStale: () => false,
  useDnsDryRun: () => ({ mutate: dryRun, isPending: false }),
  useSaveDnsRecord: () => ({ mutateAsync: saveAsync, isPending: false }),
}))
vi.mock('../../../hooks/useHubStepUp', () => ({
  hubStepUpMessage: (e: Error) => e.message,
  useHubStepUp: () => ({
    run: (fn: () => Promise<void>) => fn(),
    dialog: null,
  }),
}))
vi.mock('../../cloudflareHub/dns/PlanDiff', () => ({
  PlanDiff: () => <p>plan-diff</p>,
}))

const record = {
  id: 'r1',
  type: 'A',
  name: 'app.example.com',
  content: '1.2.3.4',
  ttl: 1,
  proxied: true,
  managed_by: 'levelrail' as const,
  modified_at: 't0',
}

describe('InlineRecordEdit', () => {
  it('previews the change with dry run, then applies it', async () => {
    const i18n = i18next.createInstance()
    await i18n.use(initReactI18next).init({
      lng: 'en',
      resources: { en: { domainDetail: en, cloudflareHub: hub } },
    })
    dryRun.mockImplementation(
      (_v: unknown, o: { onSuccess: (r: unknown) => void }) =>
        o.onSuccess({
          plan: { create: [], update: [], delete: [] },
          applied: false,
          errors: [],
        }),
    )
    saveAsync.mockResolvedValue(record)
    const onClose = vi.fn()
    render(
      <QueryClientProvider client={new QueryClient()}>
        <I18nextProvider i18n={i18n}>
          <InlineRecordEdit
            zone="z1"
            record={record}
            onClose={onClose}
            onFull={vi.fn()}
          />
        </I18nextProvider>
      </QueryClientProvider>,
    )
    const review = screen.getByRole('button', { name: 'Review change' })
    expect((review as HTMLButtonElement).disabled).toBe(true)
    fireEvent.change(screen.getByLabelText('Content'), {
      target: { value: '5.6.7.8' },
    })
    fireEvent.click(review)
    expect(dryRun.mock.calls[0]?.[0]).toMatchObject({
      zone: 'z1',
      id: 'r1',
      body: { content: '5.6.7.8', ttl: 1, proxied: true },
    })
    expect(screen.getByText('plan-diff')).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(saveAsync.mock.calls[0]?.[0]).toMatchObject({ modified_at: 't0' })
  })
})

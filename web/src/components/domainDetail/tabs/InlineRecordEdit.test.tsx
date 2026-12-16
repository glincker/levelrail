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
const notManaged = vi.fn(() => false)
const stepUpRun = vi.fn((fn: () => Promise<void>, reason?: string) => {
  void reason
  return fn()
})
vi.mock('../../../queries/cloudflareDnsEditor', () => ({
  dnsKey: (z: string) => ['dns', z],
  isNotManaged: () => notManaged(),
  isStale: () => false,
  useDnsDryRun: () => ({ mutate: dryRun, isPending: false }),
  useSaveDnsRecord: () => ({ mutateAsync: saveAsync, isPending: false }),
}))
vi.mock('../../../hooks/useHubStepUp', () => ({
  hubStepUpMessage: (e: Error) => e.message,
  useHubStepUp: () => ({
    run: (fn: () => Promise<void>, reason?: string) => stepUpRun(fn, reason),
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

async function setup(onClose = vi.fn(), onFull = vi.fn()) {
  const i18n = i18next.createInstance()
  await i18n.use(initReactI18next).init({
    lng: 'en',
    resources: { en: { domainDetail: en, cloudflareHub: hub } },
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <I18nextProvider i18n={i18n}>
        <InlineRecordEdit
          zone="z1"
          record={record}
          onClose={onClose}
          onFull={onFull}
        />
      </I18nextProvider>
    </QueryClientProvider>,
  )
  return { onClose, onFull }
}

describe('InlineRecordEdit paths', () => {
  it('applies through step-up when the dry run requires it', async () => {
    dryRun.mockImplementation(
      (_v: unknown, o: { onSuccess: (r: unknown) => void }) =>
        o.onSuccess({
          plan: { create: [], update: [], delete: [] },
          applied: false,
          errors: [],
          step_up: { required: true, reason: 'dns_write' },
        }),
    )
    saveAsync.mockResolvedValue(record)
    const { onClose } = await setup()
    fireEvent.change(screen.getByLabelText('Content'), {
      target: { value: '5.6.7.8' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Review change' }))
    fireEvent.click(screen.getByRole('button', { name: 'Apply' }))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(stepUpRun).toHaveBeenCalledWith(expect.any(Function), 'dns_write')
    expect(saveAsync).toHaveBeenCalled()
  })

  it('offers the full editor when the record is not managed', async () => {
    notManaged.mockReturnValue(true)
    dryRun.mockImplementation(
      (_v: unknown, o: { onError: (e: Error) => void }) =>
        o.onError(new Error('dns_not_managed')),
    )
    const { onFull } = await setup()
    fireEvent.change(screen.getByLabelText('Content'), {
      target: { value: '5.6.7.8' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Review change' }))
    expect(await screen.findByText(/did not create this record/)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: 'Open full editor' }))
    expect(onFull).toHaveBeenCalled()
    notManaged.mockReturnValue(false)
  })

  it('sends a changed name and type only', async () => {
    dryRun.mockImplementation(() => undefined)
    await setup()
    fireEvent.change(screen.getByLabelText('Name'), {
      target: { value: 'www.example.com' },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Review change' }))
    expect(dryRun.mock.calls.at(-1)?.[0]).toMatchObject({
      body: { name: 'www.example.com' },
    })
    expect(dryRun.mock.calls.at(-1)?.[0]).not.toMatchObject({
      body: { type: expect.anything() as unknown },
    })
  })
})

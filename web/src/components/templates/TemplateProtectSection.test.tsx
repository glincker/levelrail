import { beforeEach, describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import { TemplateProtectSection } from './TemplateProtectSection'

const local = { id: 'bt_local', name: 'disk', provider: 'local' }
const remote = { id: 'bt_remote', name: 'offsite', provider: 'r2' }
let targets = [local]

vi.mock('../CreateBackupTargetDialog', () => ({
  CreateBackupTargetDialog: () => (
    <form aria-label="new target">
      <button type="submit">Connect bucket</button>
    </form>
  ),
}))
vi.mock('../../queries/backupTargets', () => ({
  useBackupTargetsOptional: () => ({ data: targets, isSuccess: true }),
}))
vi.mock('../../queries/composeStack', () => ({
  usePlanTemplateInstall: () => ({
    reset: vi.fn(),
    mutate: vi.fn(),
    isPending: false,
    isError: false,
  }),
}))

function section(onTargetChange: (id: string) => void) {
  return (
    <TemplateProtectSection
      templateId="ghost"
      enabled
      onEnabledChange={vi.fn()}
      targetId=""
      onTargetChange={onTargetChange}
      input={() => ({ name: 'ghost' })}
    />
  )
}

describe('TemplateProtectSection', () => {
  beforeEach(() => {
    targets = [local]
  })

  it('adds a remote target in place and selects it', async () => {
    const onTargetChange = vi.fn()
    const { rerender } = render(section(onTargetChange))
    await screen.findByRole('button', { name: 'Connect bucket' })
    targets = [local, remote]
    rerender(section(onTargetChange))
    expect(onTargetChange).toHaveBeenCalledWith('bt_remote')
  })

  it('does not submit the surrounding install form', async () => {
    const onSubmit = vi.fn()
    render(<div onSubmit={onSubmit}>{section(vi.fn())}</div>)
    fireEvent.submit(await screen.findByRole('form', { name: 'new target' }))
    expect(onSubmit).not.toHaveBeenCalled()
  })
})

import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import en from '../../locales/en/healthFix.json'
import { RaiseMemoryButton } from './RaiseMemoryButton'

const apply = vi.fn()
const causes = vi.fn()
vi.mock('../../hooks/useCanDeploy', () => ({ useCanDeploy: () => true }))
vi.mock('../../queries/diagnosis', () => ({
  useDiagnosis: () => ({ data: { causes: causes() as unknown } }),
  useApplyDiagnosisFix: () => ({
    mutate: apply,
    reset: vi.fn(),
    error: null,
    isPending: false,
  }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  resources: { en: { healthFix: en } },
  initAsync: false,
})

const view = () =>
  render(
    <I18nextProvider i18n={i18n}>
      <RaiseMemoryButton app="web">
        <span>fallback</span>
      </RaiseMemoryButton>
    </I18nextProvider>,
  )

describe('RaiseMemoryButton', () => {
  it('confirms, then applies the server patch', async () => {
    const fix = {
      n: 1,
      label: 'Raise',
      kind: 'patch',
      redeploy: true,
      changes: [
        {
          field: 'resources.memory_bytes',
          from: String(256 * 1024 * 1024),
          to: String(512 * 1024 * 1024),
        },
      ],
    }
    causes.mockReturnValue([{ fixes: [fix] }])
    view()
    await userEvent.click(
      screen.getByRole('button', { name: /raise to 512 MiB/i }),
    )
    expect(apply).not.toHaveBeenCalled()
    await userEvent.click(
      screen.getByRole('button', { name: 'Raise and redeploy' }),
    )
    expect(apply).toHaveBeenCalledWith(
      { fix, inputs: {}, redeploy: true },
      expect.anything(),
    )
  })

  it('keeps the fallback when there is no patch', () => {
    causes.mockReturnValue([])
    view()
    expect(screen.getByText('fallback')).toBeInTheDocument()
  })
})

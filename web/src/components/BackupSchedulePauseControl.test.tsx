import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import en from '../locales/en/dbBackupSetup.json'
import { BackupSchedulePauseControl } from './BackupSchedulePauseControl'

let allowed = true
vi.mock('@/hooks/useAbilities', () => ({
  useAbilities: () => ({ can: () => allowed }),
}))

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['dbBackupSetup'],
  resources: { en: { dbBackupSetup: en } },
})

function setup(paused: boolean) {
  const mutate = vi.fn()
  render(
    <I18nextProvider i18n={i18n}>
      <BackupSchedulePauseControl
        paused={paused}
        mutation={{ mutate, isPending: false }}
      />
    </I18nextProvider>,
  )
  return mutate
}

describe('BackupSchedulePauseControl', () => {
  it('asks before pausing', () => {
    const mutate = setup(false)
    fireEvent.click(screen.getByRole('button', { name: en.pause.pause }))
    expect(mutate).not.toHaveBeenCalled()
    expect(screen.getByText(en.pause.confirmBody)).toBeTruthy()
  })

  it('does not act without write:sensitive', () => {
    allowed = false
    const mutate = setup(true)
    const resume = screen.getByRole('button', { name: en.pause.resume })
    expect(resume.getAttribute('aria-disabled')).toBe('true')
    fireEvent.click(resume)
    expect(mutate).not.toHaveBeenCalled()
    allowed = true
  })

  it('warns while paused and resumes in one click', () => {
    const mutate = setup(true)
    expect(screen.getByText(en.pause.warning)).toBeTruthy()
    fireEvent.click(screen.getByRole('button', { name: en.pause.resume }))
    expect(mutate).toHaveBeenCalledWith(false, expect.anything())
  })
})

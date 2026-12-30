import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import backupsEn from '../../locales/en/backups.json'
import { render, screen, fireEvent } from '@testing-library/react'
import { useForm } from 'react-hook-form'
import { describe, expect, it } from 'vitest'
import { CronScheduleFields } from '../CronScheduleFields'
import type { CronFieldsValues } from '../../lib/cronSchedule'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['backups'],
  defaultNS: 'backups',
  resources: { en: { backups: backupsEn } },
  interpolation: { escapeValue: false },
})

function Harness() {
  const { control, register, formState } = useForm<CronFieldsValues>({
    defaultValues: {
      frequency: 'custom',
      time: '03:00',
      weekday: '0',
      customCron: '',
    },
  })
  return (
    <CronScheduleFields<CronFieldsValues>
      idPrefix="x"
      control={control}
      register={register}
      formState={formState}
      frequency="custom"
    />
  )
}

describe('cron words in the custom field', () => {
  it('holds "cannot read" until the field is left', () => {
    render(<Harness />)
    const input = screen.getByLabelText('Cron expression')
    fireEvent.focus(input)
    fireEvent.change(input, { target: { value: 'weekdays at' } })
    expect(screen.queryByText(/Cannot read/)).toBeNull()
    fireEvent.blur(input)
    expect(screen.getByText(/Cannot read/)).toBeTruthy()
  })

  it('accepts the offered cron with Enter', () => {
    render(<Harness />)
    const input = screen.getByLabelText('Cron expression')
    fireEvent.change(input, { target: { value: 'weekdays at 9:30' } })
    expect(screen.getByRole('button', { name: /30 9 \* \* 1-5/ })).toBeTruthy()
    fireEvent.keyDown(input, { key: 'Enter' })
    expect((input as HTMLInputElement).value).toBe('30 9 * * 1-5')
  })
})

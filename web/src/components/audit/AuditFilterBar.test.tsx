import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { AuditFilterBar } from './AuditFilterBar'
import { boundsForDays } from '../../lib/auditRange'
import auditLogEn from '../../locales/en/auditLog.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['auditLog'],
  defaultNS: 'auditLog',
  resources: { en: { auditLog: auditLogEn } },
  interpolation: { escapeValue: false },
})

describe('AuditFilterBar custom range', () => {
  it('shows date inputs for a linked range and reports a changed day', () => {
    const onChange = vi.fn()
    render(
      <I18nextProvider i18n={testI18n}>
        <AuditFilterBar
          value={{ actor: '', from: '2026-10-01' }}
          onChange={onChange}
        />
      </I18nextProvider>,
    )
    fireEvent.change(screen.getByLabelText('To date'), {
      target: { value: '2026-10-03' },
    })
    expect(onChange).toHaveBeenCalledWith({
      actor: '',
      from: '2026-10-01',
      to: '2026-10-03',
    })
  })

  it('includes the whole end day by bounding at the next midnight', () => {
    const { since, until } = boundsForDays('2026-10-01', '2026-10-01')
    expect(since).toBe(new Date('2026-10-01T00:00:00').toISOString())
    expect(until).toBe(new Date('2026-10-02T00:00:00').toISOString())
    expect(boundsForDays('soon').since).toBeUndefined()
  })
})

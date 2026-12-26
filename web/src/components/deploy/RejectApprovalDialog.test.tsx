import { describe, expect, it, vi } from 'vitest'
import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { RejectApprovalDialog } from './RejectApprovalDialog'
import riskyEn from '../../locales/en/riskyApprovals.json'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['riskyApprovals'],
  defaultNS: 'riskyApprovals',
  resources: { en: { riskyApprovals: riskyEn } },
  interpolation: { escapeValue: false },
})

describe('RejectApprovalDialog', () => {
  it.each([
    ['  wrong tag  ', 'wrong tag'],
    ['   ', undefined],
  ])('sends reason %j as %j', (typed, sent) => {
    const onConfirm = vi.fn()
    render(
      <I18nextProvider i18n={testI18n}>
        <RejectApprovalDialog
          appName="web"
          busy={false}
          onClose={vi.fn()}
          onConfirm={onConfirm}
        />
      </I18nextProvider>,
    )
    fireEvent.change(screen.getByLabelText('Reason (optional)'), {
      target: { value: typed },
    })
    fireEvent.click(screen.getByRole('button', { name: 'Reject request' }))
    expect(onConfirm).toHaveBeenCalledWith(sent)
  })
})

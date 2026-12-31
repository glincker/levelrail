import { fireEvent, render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import commonEn from '../locales/en/common.json'
import { CopyCommandButton } from './CopyCommandButton'

void i18next.use(initReactI18next).init({
  lng: 'en',
  ns: ['common'],
  defaultNS: 'common',
  resources: { en: { common: commonEn } },
})

describe('CopyCommandButton', () => {
  it('shows the command before copying', async () => {
    render(
      <CopyCommandButton
        command={{ command: 'lrail apps create --name shop', notes: [] }}
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Copy as command' }))
    expect(await screen.findByText(/--name shop/)).toBeTruthy()
  })

  it('is off while the form is invalid', () => {
    render(<CopyCommandButton command={null} />)
    expect(screen.getByRole('button')).toHaveProperty('disabled', true)
  })

  it('explains instead of offering a copy when there is no command', async () => {
    render(
      <CopyCommandButton
        command={{
          command: null,
          notes: [{ key: 'buildType', detail: 'static' }],
        }}
      />,
    )
    fireEvent.click(screen.getByRole('button', { name: 'Copy as command' }))
    expect(await screen.findByText(/static/)).toBeTruthy()
    expect(screen.queryByRole('button', { name: 'Copy' })).toBeNull()
  })
})

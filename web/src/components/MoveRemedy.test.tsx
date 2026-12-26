import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import liftMoveEn from '../locales/en/liftMove.json'
import { MoveRemedy } from './MoveRemedy'

void i18next.use(initReactI18next).init({
  lng: 'en',
  fallbackLng: 'en',
  ns: ['liftMove'],
  defaultNS: 'liftMove',
  resources: { en: { liftMove: liftMoveEn } },
  interpolation: { escapeValue: false },
})

describe('MoveRemedy', () => {
  it('shows the command with a copy button', () => {
    render(<MoveRemedy command="levelrail-cli nodes uncordon node-1" />)
    expect(
      screen.getByText('levelrail-cli nodes uncordon node-1'),
    ).toBeVisible()
    expect(screen.getByRole('button', { name: /Copy command/ })).toBeEnabled()
  })
})

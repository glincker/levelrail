import { fireEvent, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import en from '../../locales/en/models.json'
import { ReplaceHfTokenDialog } from './ReplaceHfTokenDialog'

const i18n = i18next.createInstance()
void i18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['models'],
  resources: { en: { models: en } },
})

describe('ReplaceHfTokenDialog', () => {
  it('starts empty and clears the typed token on close', () => {
    render(
      <I18nextProvider i18n={i18n}>
        <QueryClientProvider client={new QueryClient()}>
          <ReplaceHfTokenDialog modelName="m" />
        </QueryClientProvider>
      </I18nextProvider>,
    )
    const openButton = screen.getByRole('button', {
      name: en.hfTokenReplace.open,
    })
    fireEvent.click(openButton)
    const field = () =>
      screen.getByLabelText<HTMLInputElement>(en.hfTokenReplace.label)
    expect(field().value).toBe('')
    expect(screen.getByText(en.hfTokenReplace.restarts)).toBeTruthy()
    fireEvent.change(field(), { target: { value: 'hf_dummy' } })
    fireEvent.click(
      screen.getByRole('button', { name: en.hfTokenReplace.cancel }),
    )
    fireEvent.click(openButton)
    expect(field().value).toBe('')
  })
})

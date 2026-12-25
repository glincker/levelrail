import { render, screen } from '@testing-library/react'
import { MailGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { expect, it } from 'vitest'
import { NO_AUTOFILL } from '../../lib/noAutofill'
import { AuthInput, AuthInputAction } from './AuthInput'

it('reserves more room for a tick beside a button and keeps password managers out', () => {
  const clear = (
    <AuthInputAction
      icon={XGlassIcon}
      label="Clear"
      onClick={() => undefined}
    />
  )
  render(
    <>
      <AuthInput aria-label="one" icon={MailGlassIcon} actions={clear} />
      <AuthInput
        {...NO_AUTOFILL}
        aria-label="two"
        icon={MailGlassIcon}
        actions={clear}
        valid
      />
    </>,
  )
  const one = screen.getByLabelText('one')
  const two = screen.getByLabelText('two')
  expect(one.className).toContain('pr-12')
  expect(two.className).toContain('pr-20')
  expect(one.className).not.toContain('contacts-auto-fill')
  expect(two.className).toContain('contacts-auto-fill')
  expect(two.getAttribute('autocomplete')).toBe('off')
  expect(two.hasAttribute('data-1p-ignore')).toBe(true)
})

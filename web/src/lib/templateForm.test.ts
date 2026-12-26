import { describe, expect, it } from 'vitest'
import {
  buildInstallPayload,
  validateTemplateForm,
  type FormValues,
} from './templateForm'

const values: FormValues = {
  name: 'web',
  env: {},
  customDomain: true,
  domains: { app: 'https://app.example.com/' },
}

describe('template domain input', () => {
  it('accepts a pasted URL and sends the bare host', () => {
    expect(validateTemplateForm([], values)).toEqual({})
    expect(buildInstallPayload(values).domains).toEqual({
      app: 'app.example.com',
    })
  })
})

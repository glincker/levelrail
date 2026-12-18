import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { createInstance } from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import templatesEn from '../../locales/en/templates.json'
import {
  findGeneratedNames,
  findSecretPrompts,
} from '../../lib/composeVariables'
import { deployCompose } from '../../queries/compose'
import { TemplateComposeVariables } from './TemplateComposeVariables'

const COMPOSE = [
  'services:',
  '  web:',
  '    command: ["run", "${SERVICE_SECRET_WEB_COMMAND_SECRET_1}"]',
  '    environment:',
  '      DB_PASS: ${SERVICE_PASSWORD_DB}',
].join('\n')

describe('TemplateComposeVariables', () => {
  it('finds prompts and generated names from the compose text', () => {
    expect(findSecretPrompts(COMPOSE)).toEqual([
      { key: 'WEB_COMMAND_SECRET_1', service: 'web', kind: 'command' },
    ])
    expect(findGeneratedNames(COMPOSE)).toEqual(['PASSWORD_DB'])
  })

  it('renders a required password input and reports typing', async () => {
    const i18n = createInstance()
    await i18n.use(initReactI18next).init({
      lng: 'en',
      resources: { en: { templates: templatesEn } },
      ns: ['templates'],
      defaultNS: 'templates',
    })
    const onChange = vi.fn()
    render(
      <I18nextProvider i18n={i18n}>
        <TemplateComposeVariables
          prompts={findSecretPrompts(COMPOSE)}
          generated={findGeneratedNames(COMPOSE)}
          values={{}}
          onChange={onChange}
        />
      </I18nextProvider>,
    )
    const input = screen.getByLabelText('Secret used in the web start command')
    expect(input).toHaveAttribute('type', 'password')
    expect(input).toBeRequired()
    await userEvent.type(input, 'x')
    expect(onChange).toHaveBeenCalledWith('WEB_COMMAND_SECRET_1', 'x')
    expect(screen.getByText(/Generated on install: PASSWORD_DB/)).toBeVisible()
  })

  it('sends values in a JSON envelope, not in the YAML or URL', async () => {
    const fetchMock = vi
      .fn()
      .mockResolvedValue(new Response('{"app_id":"a","services":[]}'))
    vi.stubGlobal('fetch', fetchMock)
    await deployCompose('a', COMPOSE, undefined, {
      WEB_COMMAND_SECRET_1: 'hunter2',
    })
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    expect(url).not.toContain('hunter2')
    expect(init.headers).toEqual({ 'Content-Type': 'application/json' })
    expect(JSON.parse(init.body as string)).toEqual({
      compose_yaml: COMPOSE,
      env: { WEB_COMMAND_SECRET_1: 'hunter2' },
    })
    vi.unstubAllGlobals()
  })
})

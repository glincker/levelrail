import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import { getCheckCta } from './doctorCheckCtas'
import fixitEn from '../locales/en/fixit.json'
import type { DoctorCheck } from '../queries/systemDoctor'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['fixit'],
  defaultNS: 'fixit',
  resources: { en: { fixit: fixitEn } },
  interpolation: { escapeValue: false },
})

function check(over: Partial<DoctorCheck>): DoctorCheck {
  return {
    code: 'container_runtime',
    name: 'Container runtime',
    status: 'warn',
    message: 'm',
    ...over,
  }
}

describe('CTA targets', () => {
  it('sends each check to its own page, not a general one', () => {
    const disk = getCheckCta(check({ code: 'disk_space' }))
    expect(disk?.action).toMatchObject({
      props: { to: '/settings/cleanup', search: { tab: 'disk' } },
    })
    const docker = getCheckCta(check({ code: 'docker', status: 'fail' }))
    expect(docker?.action).toMatchObject({
      props: {
        path: '/troubleshooting#docker-permission-denied-when-the-control-plane-starts',
      },
    })
    expect(getCheckCta(check({ code: 'disk_space', status: 'ok' }))).toBeNull()
  })
})

describe('container_runtime CTA', () => {
  it('shows engine kind and support level, and points at the socket setting', () => {
    const cta = getCheckCta(
      check({ engine_kind: 'colima', support_level: 'best-effort' }),
    )
    render(<I18nextProvider i18n={testI18n}>{cta?.message}</I18nextProvider>)
    expect(screen.getByText(/APP_CONTAINER_RUNTIME_SOCKET/)).toBeInTheDocument()
    render(<I18nextProvider i18n={testI18n}>{cta?.action}</I18nextProvider>)
    expect(screen.getByText(/Colima/)).toBeInTheDocument()
    expect(screen.getByText(/Best effort/)).toBeInTheDocument()
  })

  it('labels an unverified unknown engine', () => {
    const cta = getCheckCta(
      check({ engine_kind: 'unknown', support_level: 'unverified' }),
    )
    render(<I18nextProvider i18n={testI18n}>{cta?.action}</I18nextProvider>)
    expect(screen.getByText(/Unknown engine/)).toBeInTheDocument()
    expect(screen.getByText(/Unverified/)).toBeInTheDocument()
  })

  it('shows nothing for an ok check without runtime data', () => {
    expect(getCheckCta(check({ status: 'ok' }))).toBeNull()
  })
})

describe('command-only checks link to the page that fixes them', () => {
  it.each([
    ['notify_reachable', '/settings/notification-channels', 'channels'],
    ['token_hygiene', '/settings/tokens', 'tokens'],
    ['tokens_hygiene', '/settings/tokens', 'tokens'],
    ['update_available', '/settings/updates', 'updates'],
  ] as const)('%s', (code, to, key) => {
    const cta = getCheckCta(check({ code }))
    expect(cta?.action).toMatchObject({ props: { to } })
    render(<I18nextProvider i18n={testI18n}>{cta?.message}</I18nextProvider>)
    expect(screen.getByText(fixitEn.cta[key].message)).toBeInTheDocument()
    expect(getCheckCta(check({ code, status: 'ok' }))).toBeNull()
  })
})

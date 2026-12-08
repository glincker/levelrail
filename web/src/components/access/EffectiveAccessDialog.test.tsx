import { render, screen } from '@testing-library/react'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it } from 'vitest'
import { EffectiveAccessDialog } from './EffectiveAccessDialog'
import teamsEn from '../../locales/en/teams.json'
import type { EffectiveAccess } from '../../queries/effectiveAccess'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['teams'],
  defaultNS: 'teams',
  resources: { en: { teams: teamsEn } },
  interpolation: { escapeValue: false },
})

const FIXTURE: EffectiveAccess = {
  subject: { kind: 'user', id: 'u1', name: 'dev@example.com' },
  projects: [
    {
      id: 'p1',
      name: 'Shop',
      team_id: 't1',
      role: 'developer',
      abilities: ['read', 'deploy', 'write'],
      why: 'role developer in team Core',
      apps: [
        {
          name: 'web',
          abilities: ['read', 'deploy'],
          denied: [{ ability: 'write', reason: 'policy blocks writes' }],
        },
      ],
    },
  ],
}

describe('EffectiveAccessDialog', () => {
  it('renders a project and app matrix with denial reasons', () => {
    render(
      <I18nextProvider i18n={testI18n}>
        <EffectiveAccessDialog
          open
          onOpenChange={() => {}}
          name="dev@example.com"
          data={FIXTURE}
          loading={false}
        />
      </I18nextProvider>,
    )
    expect(screen.getByText('Shop')).toBeInTheDocument()
    expect(screen.getByText('web')).toBeInTheDocument()
    expect(screen.getAllByLabelText('Read: allowed')).toHaveLength(2)
    const denied = screen.getAllByLabelText('Write: denied')[0]
    expect(denied?.closest('td')).toHaveAttribute(
      'title',
      'policy blocks writes',
    )
  })
})

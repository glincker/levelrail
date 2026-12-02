import { render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import i18next from 'i18next'
import { I18nextProvider, initReactI18next } from 'react-i18next'
import { describe, expect, it, vi } from 'vitest'
import privateNetworksEn from '../../../locales/en/privateNetworks.json'
import { MemberDnsNames } from './PrivateNetworksPanel'

const testI18n = i18next.createInstance()
void testI18n.use(initReactI18next).init({
  lng: 'en',
  ns: ['privateNetworks'],
  defaultNS: 'privateNetworks',
  resources: { en: { privateNetworks: privateNetworksEn } },
  interpolation: { escapeValue: false },
})

describe('MemberDnsNames', () => {
  it('copies a name and explains members without one', async () => {
    const user = userEvent.setup()
    const write = vi.spyOn(navigator.clipboard, 'writeText')
    render(
      <I18nextProvider i18n={testI18n}>
        <MemberDnsNames
          members={['shop', 'edge', 'idle', 'db-x']}
          names={[
            { app: 'shop', names: ['shop', 'db'] },
            { app: 'db-x', names: [], withheld: ['db-x'] },
          ]}
          remoteApps={['edge']}
        />
      </I18nextProvider>,
    )
    await user.click(screen.getByRole('button', { name: 'Copy name db' }))
    expect(write).toHaveBeenCalledWith('db')
    expect(screen.getByText(/runs on another node\): edge/)).toBeInTheDocument()
    expect(screen.getByText('No DNS name yet: idle')).toBeInTheDocument()
    expect(screen.getByText(/Withheld .*: db-x \(db-x\)/)).toBeInTheDocument()
    expect(
      screen.queryByRole('group', { name: 'DNS names of db-x' }),
    ).not.toBeInTheDocument()
  })
})

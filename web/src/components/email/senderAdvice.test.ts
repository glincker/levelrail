import { describe, expect, it } from 'vitest'
import { adviseSender, ownDomainOf, rejectedDomain } from './senderAdvice'

describe('ownDomainOf', () => {
  it('takes the parent of a server name', () => {
    expect(ownDomainOf('panel.acme.io')).toBe('acme.io')
    expect(ownDomainOf('acme.io')).toBe('acme.io')
    expect(ownDomainOf('acme.co.uk')).toBe('acme.co.uk')
    expect(ownDomainOf('panel.acme.co.uk')).toBe('acme.co.uk')
  })

  it('refuses names nobody can verify', () => {
    for (const host of [
      '203.0.113.10',
      '203-0-113-10.sslip.io',
      'app.10.0.0.1.nip.io',
      'panel.example.com',
      'box.local',
      'localhost',
      undefined,
    ])
      expect(ownDomainOf(host)).toBeNull()
  })
})

describe('adviseSender', () => {
  it('recommends an address on the operator domain with a mail subdomain', () => {
    expect(
      adviseSender({ backend: 'resend' }, [undefined, 'panel.acme.io']),
    ).toMatchObject({
      recommended: 'notifications@acme.io',
      alternatives: ['noreply@acme.io', 'notifications@mail.acme.io'],
      subdomain: 'mail.acme.io',
    })
  })

  it('offers nothing without a domain', () => {
    expect(
      adviseSender({ backend: 'postmark' }, ['1.2.3.4.sslip.io']),
    ).toMatchObject({ recommended: null, alternatives: [] })
  })

  it('uses the Mailgun sending domain as it is', () => {
    expect(
      adviseSender({ backend: 'mailgun', mailgun_domain: 'mg.acme.io' }, []),
    ).toMatchObject({
      recommended: 'notifications@mg.acme.io',
      subdomain: null,
    })
  })

  it('sends as the signed in mailbox for Google and Microsoft', () => {
    for (const smtp_host of ['smtp.gmail.com', 'smtp.office365.com'])
      expect(
        adviseSender(
          { backend: 'smtp', smtp_host, smtp_username: 'ops@acme.io' },
          ['panel.other.io'],
        ),
      ).toMatchObject({ recommended: 'ops@acme.io', alternatives: [] })
  })
})

describe('rejectedDomain', () => {
  it('flags free mailboxes only on domain verifying services', () => {
    expect(rejectedDomain('resend', 'a@gmail.com')).toBe('gmail.com')
    expect(rejectedDomain('brevo', 'a@1.2.3.4.nip.io')).toBe('1.2.3.4.nip.io')
    expect(rejectedDomain('resend', 'a@acme.io')).toBeNull()
    expect(rejectedDomain('gmail', 'a@gmail.com')).toBeNull()
    expect(rejectedDomain('smtp', 'a@gmail.com')).toBeNull()
  })
})

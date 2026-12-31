import { describe, expect, it } from 'vitest'
import { parseSmtpPaste } from './smtpPaste'

describe('parseSmtpPaste', () => {
  it('reads env lines in any order and spelling', () => {
    expect(
      parseSmtpPaste(
        'EMAIL_FROM="App <app@example.com>"\nSMTP_PASSWORD=p\nMAIL_HOST=smtp.example.com\nSMTP_USERNAME=u\nSMTP_PORT=587',
      ),
    ).toEqual({
      host: 'smtp.example.com',
      port: 587,
      username: 'u',
      password: 'p',
      from: 'app@example.com',
      tlsMode: 'starttls',
    })
  })

  it.each([
    ['smtps://u%40x:p%3A@smtp.example.com', 465, 'tls'],
    ['smtp://u:p@smtp.example.com:25', 25, 'auto'],
    ['SMTP_URL=smtp://smtp.example.com', 587, 'starttls'],
  ])('reads %s', (text, port, tlsMode) => {
    expect(parseSmtpPaste(text)).toMatchObject({ port, tlsMode })
  })

  it.each([
    '',
    'hello',
    'SMTP_USER=u',
    'SMTP_HOST=h\nSMTP_PORT=x',
    'https://x',
  ])('refuses %j', (text) => {
    expect(parseSmtpPaste(text)).toBeNull()
  })
})

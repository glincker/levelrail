import { describe, expect, it } from 'vitest'
import { connectionUrlProblem, parseConnectionUrl } from './connectDatabaseUrl'

describe('parseConnectionUrl', () => {
  it.each([
    ['postgres://u:p@db.example.com/shop', 'postgres', '5432', 'prefer'],
    [
      'postgresql://u:p@h:6000/shop?sslmode=verify-full',
      'postgres',
      '6000',
      'verify-full',
    ],
    ['mysql://u:p@h/shop?ssl-mode=REQUIRED', 'mysql', '3306', 'require'],
    ['mariadb://u:p@h/shop?ssl=false', 'mariadb', '3306', 'disable'],
    ['mongodb://u:p@h/shop', 'mongodb', '27017', 'disable'],
    ['mongodb+srv://u:p@c0.example.net/shop', 'mongodb', '27017', 'require'],
    ['redis://:p@h/0', 'redis', '6379', 'disable'],
    ['rediss://:p@h:6380', 'redis', '6380', 'require'],
    [
      'DATABASE_URL="postgres://u:p@h/shop?tls=true"',
      'postgres',
      '5432',
      'require',
    ],
  ])('reads %s', (text, engine, port, tls) => {
    expect(parseConnectionUrl(text)).toMatchObject({ engine, port, tls })
  })

  it('decodes credentials, unwraps IPv6 and names it after the database', () => {
    expect(
      parseConnectionUrl(
        'postgres://a%40b:p%3Aw%23@[2001:db8::1]:5433/My_Shop',
      ),
    ).toMatchObject({
      username: 'a@b',
      password: 'p:w#',
      host: '2001:db8::1',
      database: 'My_Shop',
      name: 'my-shop',
    })
  })

  it('keeps the first host of a mongodb seed list', () => {
    expect(
      parseConnectionUrl('mongodb://u:p@a:27017,b:27017/db'),
    ).toMatchObject({ host: 'a', port: '27017', extraHosts: true })
  })

  it.each([
    ['', 'scheme'],
    ['hello', 'scheme'],
    ['https://h/db', 'scheme'],
    ['postgres:///db', 'host'],
    ['postgres://u:12#x@h/db', 'malformed'],
    ['postgres://u:12?x@h/db', 'malformed'],
    ['postgres://u:12/x@h/db', 'malformed'],
    ['postgres://u:p@h:99999/db', 'malformed'],
    ['postgres://u:%E0%A4@h/db', 'malformed'],
    ['postgres://u:p@h/db extra', 'malformed'],
    [`postgres://u:p@h/${'a'.repeat(3000)}`, 'malformed'],
  ])('refuses %s', (text, why) => {
    expect(parseConnectionUrl(text)).toBeNull()
    expect(connectionUrlProblem(text)).toBe(why)
  })
})

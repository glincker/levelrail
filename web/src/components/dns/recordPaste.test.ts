import { describe, expect, it } from 'vitest'
import { fitRecord, parseRecordText } from './recordPaste'

const parse = (text: string) => parseRecordText(text, 'example.com')

describe('parseRecordText', () => {
  it.each([
    ['www 300 IN CNAME target.net.', 'CNAME', 'www', 300, 'target.net.'],
    ['example.com. IN 1h A 203.0.113.7 ; web', 'A', '@', 3600, '203.0.113.7'],
    ['@ IN MX 10 mail.example.com.', 'MX', '@', null, '10 mail.example.com.'],
    ['A\twww.example.com\t203.0.113.7\tAuto', 'A', 'www', 1, '203.0.113.7'],
    ['api\tAAAA\t600\t2001:db8::1', 'AAAA', 'api', 600, '2001:db8::1'],
    ['Type\tName\tValue\nTXT\t@\t"hi there"', 'TXT', '@', null, 'hi there'],
    ['203.0.113.7', 'A', null, null, '203.0.113.7'],
    ['2001:db8::1', 'AAAA', null, null, '2001:db8::1'],
    ['"v=spf1 -all"', 'TXT', null, null, 'v=spf1 -all'],
  ])('reads %j', (text, type, name, ttl, value) => {
    expect(parse(text)).toEqual({ type, name, ttl, value })
  })

  it.each([
    '',
    'hello',
    'host.example.net',
    'www IN A not-an-address',
    'www.other.org. IN A 203.0.113.7',
    'MX\t@\tmail.example.com\t10\t300',
    'a 300 IN A 203.0.113.7\nb 300 IN A 203.0.113.8',
  ])('refuses %j', (text) => {
    expect(parse(text)).toBeNull()
  })

  it('says what the provider cannot take', () => {
    const caps = {
      proxied: false,
      routing: false,
      health_checks: false,
      apex_cname: false,
    }
    const cname = parse('@ IN CNAME x.net.')
    const short = parse('www 5 IN A 203.0.113.7')
    expect(cname && fitRecord(cname, caps)).toEqual({
      record: null,
      refused: 'apexCname',
    })
    expect(short && fitRecord(short, caps)).toMatchObject({
      record: { ttl: null },
      refused: 'ttl',
    })
  })
})

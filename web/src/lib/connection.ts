const LOOPBACK_IPV4 = /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/

// *.localhost is reserved for loopback, so traffic to it never leaves the machine.
function isLoopbackHost(hostname: string): boolean {
  const host = hostname.toLowerCase().replace(/\.$/, '')
  return (
    host === 'localhost' ||
    host.endsWith('.localhost') ||
    host === '[::1]' ||
    host === '::1' ||
    LOOPBACK_IPV4.test(host)
  )
}

// True when the page was loaded over plain HTTP from a non-loopback host,
// meaning credentials and the session cookie cross the network unencrypted.
export function isInsecureRemoteConnection(loc: {
  protocol: string
  hostname: string
}): boolean {
  return loc.protocol === 'http:' && !isLoopbackHost(loc.hostname)
}

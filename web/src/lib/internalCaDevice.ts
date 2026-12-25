import { isLanHost, isPrivateHost, urlHost } from './urlReachability'

/** The address a phone can use: this page's own or the saved dashboard address, HTTPS first. */
export function phoneBaseUrl(
  origin: string,
  dashboardUrl: string | undefined,
): string | null {
  const usable = [origin, dashboardUrl].filter((url): url is string => {
    const host = url ? urlHost(url) : null
    return !!host && (!isPrivateHost(host) || isLanHost(host))
  })
  const base = usable.find((url) => !isPlainHttp(url)) ?? usable[0]
  return base ? base.replace(/\/+$/, '') : null
}

/** Over plain HTTP someone on the network can swap the certificate on its way to the phone. */
export function isPlainHttp(url: string): boolean {
  return !/^https:/i.test(url)
}

// ref: 81c720409aa9

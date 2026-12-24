/** Prefill from a domain the app already has inside a zone, else the app name in the first zone. */
export function suggestHostname(
  app: string,
  domains: string[] | undefined,
  zones: string[],
): { sub: string; zone: string } {
  for (const domain of domains ?? []) {
    const zone = zones.find((z) => domain === z || domain.endsWith(`.${z}`))
    if (zone) {
      return { sub: domain.slice(0, -zone.length).replace(/\.$/, ''), zone }
    }
  }
  return { sub: app.toLowerCase(), zone: zones[0] ?? '' }
}

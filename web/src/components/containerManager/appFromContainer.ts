// Managed container names are "<app>-<8 hex>" (application.ContainerName), so the
// app is the prefix that matches a known app name. Orphans never match.
const SUFFIX = /^(.+)-[0-9a-f]{8}$/

export function appFromContainer(
  containerName: string,
  appNames: ReadonlySet<string>,
): string | null {
  const match = SUFFIX.exec(containerName)
  const app = match?.[1]
  return app && appNames.has(app) ? app : null
}

// ref: 04da9c9d3092

import type { Brand } from '../types/brand'

export type ClientBrand = Partial<
  Pick<Brand, 'BinaryName' | 'CLIBinaryName' | 'CLIShortName'>
>

// Mirror defaults.yaml, for text built before the brand loads.
const DEFAULT_CLIENT = 'lrail'
const DEFAULT_LONG = 'levelrail-cli'

let active = DEFAULT_CLIENT

// Shared with i18n so locale strings interpolate {{cliName}} without call-site arguments.
export const i18nClientDefaults = {
  cliName: DEFAULT_CLIENT,
  cliLongName: DEFAULT_LONG,
}

export function clientLongName(brand: ClientBrand): string {
  if (brand.CLIBinaryName) return brand.CLIBinaryName
  return brand.BinaryName ? `${brand.BinaryName}-cli` : 'cli'
}

/** clientName is the command users type: the short name, never the server binary. */
export function clientName(brand: ClientBrand): string {
  return brand.CLIShortName || clientLongName(brand)
}

export function setActiveClient(brand: ClientBrand): void {
  active = clientName(brand)
  i18nClientDefaults.cliName = active
  i18nClientDefaults.cliLongName = clientLongName(brand)
}

export function activeClient(): string {
  return active
}

export function cliCommand(brand: ClientBrand, args: string): string {
  return `${clientName(brand)} ${args}`
}

// The binary reads the data directory from its systemd unit. The Mac VM uses
// another unit name, so only there is the directory spelled out.
export function hostCommand(
  brand: ClientBrand,
  args: string,
  localVM = false,
): string {
  const bin = brand.BinaryName || 'levelrail'
  const env = localVM ? `APP_DATA_DIR=/var/lib/${bin}/data ` : ''
  return `sudo ${env}/usr/local/bin/${bin} ${args}`
}

// POSIX single quoting, so a pasted value stays one word and runs nothing.
export function shellQuote(value: string): string {
  return `'${value.replaceAll("'", `'\\''`)}'`
}

// Never use angle brackets: a shell reads them as redirects. Control
// characters can act on a terminal paste, so such a name is not repeated.
export function usernameArg(username = ''): string {
  const name = username.trim()
  const usable = name !== '' && !/\p{Cc}/u.test(name)
  return `--username ${usable ? shellQuote(name) : 'YOUR_USERNAME'}`
}

// The server cannot know its container name. The Synology guide fixes the
// project name, so only there is it spelled out.
export function containerCommand(
  brand: ClientBrand,
  args: string,
  installKind?: InstallKind,
): string {
  const bin = brand.BinaryName || 'levelrail'
  const name = installKind === 'synology' ? `${bin}-${bin}-1` : 'CONTAINER_NAME'
  return `sudo docker exec ${name} /app/${bin} ${args}`
}

export type InstallKind = 'host' | 'container' | 'synology'

export function isContainerInstall(kind?: InstallKind): boolean {
  return kind === 'container' || kind === 'synology'
}

// Recovery commands for however the server was installed.
export function recoveryCommand(
  brand: ClientBrand,
  args: string,
  localVM = false,
  installKind?: InstallKind,
): string {
  return isContainerInstall(installKind)
    ? containerCommand(brand, args, installKind)
    : hostCommand(brand, args, localVM)
}

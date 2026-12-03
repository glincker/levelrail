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

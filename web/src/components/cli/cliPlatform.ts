import { CLI_INSTALL_COMMAND } from '../../lib/cliInstall'
import { detectVisitorOS, type DesktopOS } from '../../lib/clientPlatform'

// Windows has its own PowerShell installer (install-cli.ps1); macOS and
// Linux use the shell script.
export const CLI_INSTALL_COMMAND_WINDOWS =
  'irm https://github.com/glincker/levelrail/releases/latest/download/install-cli.ps1 | iex'

export function installCommand(os: DesktopOS): string {
  return os === 'windows' ? CLI_INSTALL_COMMAND_WINDOWS : CLI_INSTALL_COMMAND
}

/** defaultInstallOS is the visitor's computer, macOS when it cannot be told. */
export function defaultInstallOS(): DesktopOS {
  const os = detectVisitorOS()
  return os === 'unknown' ? 'mac' : os
}

/** installOrder lists the visitor's OS first. */
export function installOrder(): DesktopOS[] {
  const first = defaultInstallOS()
  const all: DesktopOS[] = ['mac', 'windows', 'linux']
  return [first, ...all.filter((os) => os !== first)]
}

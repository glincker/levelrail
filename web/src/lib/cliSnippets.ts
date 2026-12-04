import { activeClient } from './cliCommand'
import { CLI_INSTALL_COMMAND } from './cliInstall'

// The one registry of common client commands; screens never retype them.
export const cliSnippets = {
  install: () => CLI_INSTALL_COMMAND,
  login: (apiUrl: string, code: string, client = activeClient()) =>
    `${client} login --api-url ${apiUrl} --code ${code}`,
  deviceLogin: (client = activeClient()) => `${client} auth login --device`,
  status: (client = activeClient()) => `${client} status`,
  appsList: (client = activeClient()) => `${client} apps list`,
  logs: (app: string, client = activeClient()) =>
    `${client} apps logs ${app} --follow`,
  wait: (app: string, client = activeClient()) => `${client} apps wait ${app}`,
  open: (app: string, client = activeClient()) => `${client} open ${app}`,
  up: (client = activeClient()) => `${client} up`,
  upgrade: (client = activeClient()) => `${client} upgrade --apply`,
  updatesDisable: (client = activeClient()) => `${client} updates disable`,
}

// ref: f46ee9fce23c

// The real CLI commands for one route, shown next to the matching UI actions.
import type { RouteRow } from './proxyModel'

const CLI = 'levelrail-cli'

export function shellQuote(value: string): string {
  return /^[A-Za-z0-9._:/-]+$/.test(value)
    ? value
    : `'${value.replaceAll("'", `'\\''`)}'`
}

export function addRouteCommand(
  domain: string,
  target: string,
  needsConfirm: boolean,
): string {
  const confirm = needsConfirm ? ' --confirm' : ''
  return `${CLI} domains standalone add ${shellQuote(domain)} --target ${shellQuote(target)}${confirm}`
}

// App routes can be explained by the server; others only get a header check.
export function traceCommand(
  row: RouteRow,
  path: string,
  method: string,
): string {
  if (row.type === 'app') {
    return `${CLI} domains explain ${shellQuote(row.app)} ${shellQuote(row.domain)} --path ${shellQuote(path)} --method ${method}`
  }
  const verb =
    method === 'GET'
      ? '-o /dev/null -D -'
      : method === 'HEAD'
        ? '-I'
        : `-o /dev/null -D - -X ${method}`
  return `curl -sS ${verb} ${shellQuote(`https://${row.domain}${path}`)}`
}

export type RouteCommandId =
  'test' | 'check' | 'edit' | 'logs' | 'renew' | 'retry' | 'remove'

export interface RouteCommand {
  id: RouteCommandId
  command: string
}

export function routeCommands(
  row: RouteRow,
  rawTarget: string,
  fronted: boolean,
): RouteCommand[] {
  const domain = shellQuote(row.domain)
  const app = row.type === 'app' ? shellQuote(row.app) : ''
  const out: RouteCommand[] = [
    { id: 'test', command: `curl -sSI ${shellQuote(`https://${row.domain}`)}` },
    { id: 'check', command: `${CLI} domains diagnose ${domain}` },
  ]
  if (row.type === 'standalone') {
    out.push({
      id: 'edit',
      command: `${CLI} domains standalone update ${domain} --target ${shellQuote(rawTarget)}`,
    })
  }
  out.push({
    id: 'logs',
    command: app
      ? `${CLI} logs access --app ${app} --host ${domain}`
      : `${CLI} logs access --host ${domain}`,
  })
  out.push({ id: 'renew', command: `${CLI} domains cert ${domain}` })
  if (fronted) {
    out.push({
      id: 'retry',
      command: `${CLI} proxy verify --domain ${domain} --retry-cert`,
    })
  }
  if (row.type === 'standalone') {
    out.push({
      id: 'remove',
      command: `${CLI} domains standalone remove ${domain}`,
    })
  }
  if (app) {
    out.push({
      id: 'remove',
      command: `${CLI} domains detach --app ${app} ${domain}`,
    })
  }
  return out
}

// ref: 797cff7f4113

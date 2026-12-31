// Downloads the app's own API as a Postman collection (v2.1), built from
// GET /api/v1/apps/{name}/api-document like `apps api-collection`
// (cmd/levelrail-cli/apps_api_collection.go). Every value is left empty.

import { apiRequest } from '../lib/apiRequest'
import { downloadText } from '../lib/sqlConsole/export'

const SCHEMA =
  'https://schema.getpostman.com/json/collection/v2.1.0/collection.json'

interface APIOperation {
  method: string
  path: string
  required?: string[]
}

export interface APIDocument {
  operations: APIOperation[] | null
  truncated: boolean
}

interface Pair {
  key: string
  value: string
}

interface CollectionRequest {
  method: string
  header: Pair[]
  url: {
    raw: string
    host: string[]
    path: string[]
    query?: Pair[]
    variable?: Pair[]
  }
  body?: { mode: string; raw: string }
}

export function buildCollection(
  app: string,
  baseUrl: string,
  operations: APIOperation[],
) {
  const item = operations.map((op) => {
    const header: Pair[] = []
    const query: Pair[] = []
    const variable: Pair[] = []
    const body: Record<string, string> = {}
    let hasBody = false
    const path = op.path
      .replace(/^\/+|\/+$/g, '')
      .split('/')
      .map((segment) => {
        const name = /^\{(.*)\}$/.exec(segment)?.[1]
        if (name === undefined) return segment
        variable.push({ key: name, value: '' })
        return `:${name}`
      })
    for (const required of op.required ?? []) {
      const colon = required.indexOf(':')
      const kind = colon < 0 ? required : required.slice(0, colon)
      const name = colon < 0 ? '' : required.slice(colon + 1)
      if (kind === 'query') query.push({ key: name, value: '' })
      else if (kind === 'header') header.push({ key: name, value: '' })
      else if (kind === 'body') {
        hasBody = true
        if (name) body[name] = ''
      }
    }
    let raw = `{{baseUrl}}/${path.join('/')}`
    if (query.length > 0) raw += `?${query.map((q) => `${q.key}=`).join('&')}`
    const request: CollectionRequest = {
      method: op.method.toUpperCase(),
      header,
      url: {
        raw,
        host: ['{{baseUrl}}'],
        path,
        ...(query.length > 0 ? { query } : {}),
        ...(variable.length > 0 ? { variable } : {}),
      },
    }
    if (hasBody) {
      header.push({ key: 'Content-Type', value: 'application/json' })
      request.body = { mode: 'raw', raw: JSON.stringify(body, null, 2) }
    }
    return { name: `${request.method} ${op.path}`, request }
  })
  return {
    info: { name: app, schema: SCHEMA },
    item,
    variable: [{ key: 'baseUrl', value: baseUrl }],
  }
}

export async function downloadApiCollection(
  app: string,
  baseUrl: string,
): Promise<{ count: number; truncated: boolean }> {
  const doc = await apiRequest<APIDocument>(
    `/api/v1/apps/${encodeURIComponent(app)}/api-document`,
    { fallbackMessage: 'read API document failed' },
  )
  const collection = buildCollection(app, baseUrl, doc.operations ?? [])
  const url = URL.createObjectURL(
    new Blob([JSON.stringify(collection, null, 2) + '\n'], {
      type: 'application/json',
    }),
  )
  const a = document.createElement('a')
  a.href = url
  a.download = `${app}-api-collection.json`
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
  return { count: collection.item.length, truncated: doc.truncated }
}

/** Saves the document stored for one deploy, as the server returns it. */
export async function downloadApiDocument(
  app: string,
  deployId: string,
): Promise<void> {
  const doc = await apiRequest<APIDocument>(
    `/api/v1/apps/${encodeURIComponent(app)}/api-document?deploy=${encodeURIComponent(deployId)}`,
    { fallbackMessage: 'read API document failed' },
  )
  downloadText(
    `${app}-api-document.json`,
    'application/json',
    JSON.stringify(doc, null, 2) + '\n',
  )
}

// ref: b9d5cdc2a889

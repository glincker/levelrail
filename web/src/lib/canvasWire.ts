import { ApiError, readErrorMessage } from './apiError'

async function send(url: string, init: RequestInit, what: string) {
  const res = await fetch(url, init)
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `${what} failed: ${String(res.status)}`),
    )
  }
}

const json = (method: string, body: unknown): RequestInit => ({
  method,
  headers: { 'Content-Type': 'application/json' },
  body: JSON.stringify(body),
})

// Installs a catalog template with the caller's own session, like any other install.
export function installCanvasTemplate(
  templateId: string,
  name: string,
  installable: boolean,
) {
  const base = `/api/v1/service-templates/${encodeURIComponent(templateId)}`
  return installable
    ? send(`${base}/install`, json('POST', { name }), 'install template')
    : send(`${base}/deploy`, { method: 'POST' }, 'deploy template')
}

// Sets one plain env var through the merge route, which leaves every other key alone.
export function setAppEnvVar(app: string, key: string, value: string) {
  return send(
    `/api/v1/apps/${encodeURIComponent(app)}/env`,
    json('PUT', { set: { [key]: value } }),
    'set env var',
  )
}

// ref: f12e8adfe3d4

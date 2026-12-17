import { ApiError, readErrorMessage } from '../lib/apiError'

export type CertExportFormat = 'pem-bundle' | 'pfx' | 'jks' | 'k8s-secret'

export interface CertExportSource {
  kind: 'library' | 'domain' | 'acme'
  id?: string
  version?: number
  app?: string
  host?: string
}

export interface CertExportRequest {
  source: CertExportSource
  format: CertExportFormat
  includeKey: boolean
  name?: string
  namespace?: string
  password?: string
  legacy?: boolean
}

export interface CertExportFile {
  blob: Blob
  filename: string
}

function filenameFrom(header: string | null): string {
  const m = header ? /filename="([^"]+)"/.exec(header) : null
  return m?.[1] ?? 'certificate.pem'
}

export async function exportCertificate(
  req: CertExportRequest,
): Promise<CertExportFile> {
  const res = await fetch('/api/v1/tls/export', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      source: req.source,
      format: req.format,
      include_key: req.includeKey,
      confirm_private_key: req.includeKey,
      name: req.name,
      namespace: req.namespace,
      password: req.password,
      legacy: req.legacy,
    }),
  })
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `export failed: ${res.status}`),
    )
  }
  return {
    blob: await res.blob(),
    filename: filenameFrom(res.headers.get('Content-Disposition')),
  }
}

// ref: 19892cef72d2

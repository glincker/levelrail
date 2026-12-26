// POST /api/v1/apps/{name}/compose/upload (internal/api/compose_upload.go): ndjson log, then one result line.

import { ApiError, readErrorMessage } from '../lib/apiError'

export interface ComposeUploadInput {
  appName: string
  file: File
  composePath: string
  onLog: (line: string) => void
}

interface UploadEvent {
  log?: string
  done?: boolean
  status?: number
  body?: { error?: string }
}

export class ComposeUploadInterrupted extends Error {}

export async function uploadCompose({
  appName,
  file,
  composePath,
  onLog,
}: ComposeUploadInput): Promise<void> {
  const form = new FormData()
  // The server reads parts in order: request first, then archive.
  if (composePath) {
    form.append('request', JSON.stringify({ compose_path: composePath }))
  }
  const zip = file.name.toLowerCase().endsWith('.zip')
  form.append(
    'archive',
    new Blob([file], { type: zip ? 'application/zip' : 'application/gzip' }),
    file.name,
  )
  const res = await fetch(
    `/api/v1/apps/${encodeURIComponent(appName)}/compose/upload`,
    {
      method: 'POST',
      headers: { Accept: 'application/x-ndjson' },
      body: form,
    },
  )
  if (!res.ok) {
    throw new ApiError(
      res.status,
      await readErrorMessage(res, `upload failed: ${res.status}`),
    )
  }
  const reader = res.body?.getReader()
  if (!reader) throw new ComposeUploadInterrupted()
  const decoder = new TextDecoder()
  let buffer = ''
  for (;;) {
    const { done, value } = await reader.read()
    buffer += decoder.decode(value, { stream: !done })
    const lines = buffer.split('\n')
    buffer = done ? '' : (lines.pop() ?? '')
    for (const line of lines) {
      if (!line.trim()) continue
      let event: UploadEvent
      try {
        event = JSON.parse(line) as UploadEvent
      } catch {
        // A line cut off by a dropped connection, not a server answer.
        throw new ComposeUploadInterrupted()
      }
      if (event.log) onLog(event.log)
      if (!event.done) continue
      const status = event.status ?? 500
      if (status >= 400) {
        throw new ApiError(
          status,
          event.body?.error ?? `upload failed: ${status}`,
        )
      }
      return
    }
    if (done) throw new ComposeUploadInterrupted()
  }
}

// ref: cd2e27b446eb

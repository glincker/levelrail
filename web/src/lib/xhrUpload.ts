import { ApiError } from './apiError'

function parseErrorBody(text: string, fallback: string): string {
  try {
    const body = JSON.parse(text) as { error?: string; message?: string }
    return body.error ?? body.message ?? fallback
  } catch {
    return fallback
  }
}

/** XHR rather than fetch because only XHR reports upload progress. */
export function xhrUpload<T>(
  url: string,
  body: Blob,
  contentType: string,
  onProgress: (fraction: number) => void,
): Promise<T> {
  return new Promise((resolve, reject) => {
    const xhr = new XMLHttpRequest()
    xhr.open('POST', url)
    xhr.setRequestHeader('Content-Type', contentType)
    xhr.upload.onprogress = (e) => {
      if (e.lengthComputable && e.total > 0) onProgress(e.loaded / e.total)
    }
    xhr.onerror = () => reject(new ApiError(0, 'network'))
    xhr.onload = () => {
      if (xhr.status >= 200 && xhr.status < 300) {
        resolve(JSON.parse(xhr.responseText) as T)
        return
      }
      reject(
        new ApiError(
          xhr.status,
          parseErrorBody(xhr.responseText, `upload failed: ${xhr.status}`),
        ),
      )
    }
    xhr.send(body)
  })
}

// ref: 5bbe3fb8adc1

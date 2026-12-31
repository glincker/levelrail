// One expandable row in the API explorer (routes/settings/api-explorer.tsx):
// method/path/ability summary, and once expanded, path-parameter inputs,
// a request body editor for mutating methods, and a "Try it" button that
// fires a real fetch against this same origin using the browser's own
// session cookie, exactly like every other settings page's own queries.

import { useTranslation } from 'react-i18next'
import { Summary } from '@/components/ui/summary'
import { useEffect, useMemo, useRef, useState } from 'react'
import { ChevronDownGlassIcon } from '@thesvg/ui-react'
import { cn } from '@/lib/utils'
import { pathParamNames } from '@/lib/apiExplorerPath'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Textarea } from '@/components/ui/textarea'
import {
  Collapsible,
  CollapsibleTrigger,
  CollapsiblePanel,
} from '@/components/ui/collapsible'
import type { OpenAPIRoute } from '@/queries/openapi'
import { CodeBlock } from '@/components/ui/code-block'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { curlForRequest } from '@/lib/apiSnippets'
import { useServerBase } from '@/lib/serverAddress'

const methodBadgeVariant: Record<
  string,
  'default' | 'success' | 'warning' | 'destructive' | 'muted'
> = {
  GET: 'success',
  POST: 'default',
  PUT: 'warning',
  PATCH: 'warning',
  DELETE: 'destructive',
}

const bodyMethods = new Set(['POST', 'PUT', 'PATCH'])

interface TryItResult {
  status: number
  ok: boolean
  body: string
  durationMs: number
}

async function sendTryItRequest(
  method: string,
  path: string,
  body: string,
): Promise<TryItResult> {
  const started = performance.now()
  const init: RequestInit = { method }
  if (bodyMethods.has(method) && body.trim()) {
    init.headers = { 'Content-Type': 'application/json' }
    init.body = body
  }
  try {
    const res = await fetch(path, init)
    const text = await res.text()
    let pretty = text
    try {
      pretty = JSON.stringify(JSON.parse(text), null, 2)
    } catch {
      // Not JSON (empty body, plain text error page): show it verbatim.
    }
    return {
      status: res.status,
      ok: res.ok,
      body: pretty,
      durationMs: performance.now() - started,
    }
  } catch (err) {
    return {
      status: 0,
      ok: false,
      body: err instanceof Error ? err.message : String(err),
      durationMs: performance.now() - started,
    }
  }
}

export function ApiExplorerRoute({
  route,
  initialOpen = false,
  onToggle,
}: {
  route: OpenAPIRoute
  initialOpen?: boolean
  onToggle?: (open: boolean) => void
}) {
  const { t } = useTranslation('panelCopy')
  const [open, setOpen] = useState(initialOpen)
  // A route opened by a link is scrolled to once.
  const [linked] = useState(initialOpen)
  const rootRef = useRef<HTMLDivElement>(null)
  useEffect(() => {
    if (linked) rootRef.current?.scrollIntoView?.({ block: 'start' })
  }, [linked])
  const paramNames = useMemo(() => pathParamNames(route.path), [route.path])
  const [paramValues, setParamValues] = useState<Record<string, string>>({})
  const [requestBody, setRequestBody] = useState(
    route.requestBody ? JSON.stringify(route.requestBody, null, 2) : '',
  )
  const [sending, setSending] = useState(false)
  const [result, setResult] = useState<TryItResult | null>(null)

  const resolvedPath = useMemo(() => {
    let p = route.path
    for (const name of paramNames) {
      const value = paramValues[name]?.trim()
      p = p.replace(
        `{${name}}`,
        value ? encodeURIComponent(value) : `{${name}}`,
      )
    }
    return p
  }, [route.path, paramNames, paramValues])

  const { base } = useServerBase()

  const missingParams = paramNames.some((name) => !paramValues[name]?.trim())
  const isMutating = bodyMethods.has(route.method) || route.method === 'DELETE'

  async function handleTryIt() {
    setSending(true)
    setResult(await sendTryItRequest(route.method, resolvedPath, requestBody))
    setSending(false)
  }

  return (
    <div ref={rootRef}>
      <Collapsible
        open={open}
        onOpenChange={(next) => {
          setOpen(next)
          onToggle?.(next)
        }}
      >
        <CollapsibleTrigger className="flex items-center gap-3 px-3 py-2.5">
          <Badge
            variant={methodBadgeVariant[route.method] ?? 'default'}
            className="w-16 shrink-0 justify-center font-mono"
          >
            {route.method}
          </Badge>
          <TruncatedText
            as="code"
            text={route.path}
            className="min-w-0 flex-1 truncate text-left text-sm"
          />
          <Badge variant="outline" className="shrink-0 font-mono text-xs">
            {route.ability}
          </Badge>
          <ChevronDownGlassIcon
            className={cn(
              'size-5 shrink-0 text-muted-foreground transition-transform',
              open && 'rotate-180',
            )}
          />
        </CollapsibleTrigger>
        <CollapsiblePanel>
          <div className="space-y-4 border-t border-border px-3 py-3">
            <p className="text-sm text-muted-foreground">
              {route.description || (
                <span className="italic">{t('api.noDescription')}</span>
              )}
            </p>

            {paramNames.length > 0 && (
              <div className="grid gap-3 sm:grid-cols-2">
                {paramNames.map((name) => (
                  <div key={name} className="space-y-1">
                    <Label htmlFor={`${route.method}-${route.path}-${name}`}>
                      {name}
                    </Label>
                    <Input
                      id={`${route.method}-${route.path}-${name}`}
                      value={paramValues[name] ?? ''}
                      onChange={(e) =>
                        setParamValues((prev) => ({
                          ...prev,
                          [name]: e.target.value,
                        }))
                      }
                      placeholder={name}
                    />
                  </div>
                ))}
              </div>
            )}

            {bodyMethods.has(route.method) && (
              <div className="space-y-1">
                <Label htmlFor={`${route.method}-${route.path}-body`}>
                  {t('api.requestBody')}
                </Label>
                <Textarea
                  id={`${route.method}-${route.path}-body`}
                  value={requestBody}
                  onChange={(e) => setRequestBody(e.target.value)}
                  rows={6}
                  className="font-mono text-xs"
                  placeholder="{}"
                />
              </div>
            )}

            {route.responseBody !== undefined && (
              <details className="text-xs text-muted-foreground">
                <Summary className="select-none">
                  {t('api.exampleResponse')}
                </Summary>
                <CodeBlock
                  className="mt-1"
                  code={JSON.stringify(route.responseBody, null, 2)}
                  language="json"
                />
              </details>
            )}

            <div className="flex flex-wrap items-center gap-2">
              <Button
                size="sm"
                onClick={() => void handleTryIt()}
                disabled={sending || missingParams}
              >
                {sending ? t('api.sending') : t('api.tryIt')}
              </Button>
              <code className="min-w-0 flex-1 truncate text-xs text-muted-foreground">
                {route.method} {resolvedPath}
              </code>
            </div>
            {isMutating && (
              <p className="text-xs text-tone-warning">
                {t('api.mutating', { method: route.method })}
              </p>
            )}

            {!missingParams && (
              <details className="text-xs text-muted-foreground">
                <Summary className="select-none">curl</Summary>
                <CodeBlock
                  className="mt-1"
                  language="shell"
                  wrap
                  code={curlForRequest(
                    route.method,
                    `${base}${resolvedPath}`,
                    bodyMethods.has(route.method) ? requestBody : undefined,
                  )}
                />
              </details>
            )}

            {result && (
              <div className="space-y-1">
                <Badge variant={result.ok ? 'success' : 'destructive'}>
                  {result.status || t('api.networkError')} ·{' '}
                  {Math.round(result.durationMs)}ms
                </Badge>
                <CodeBlock
                  code={result.body}
                  language={/^\s*[[{]/.test(result.body) ? 'json' : undefined}
                />
              </div>
            )}
          </div>
        </CollapsiblePanel>
      </Collapsible>
    </div>
  )
}

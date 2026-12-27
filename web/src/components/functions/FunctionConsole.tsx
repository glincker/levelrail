import { lazy, Suspense, useState } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { ScrollGlassIcon, SendGlassIcon } from '@thesvg/ui-react'
import { StatusPill } from '@/components/kit'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { CodeBlock } from '@/components/ui/code-block'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'
import {
  useInvokeFunction,
  type InvokeInput,
  type InvokeResult,
} from '../../queries/functionInvocations'
import { useEnqueueInvocation } from '../../queries/functionAsync'
import { formatDuration, parseHeaderLines } from '../../lib/functionFormat'

const AsyncCallStatus = lazy(() => import('./AsyncCallStatus'))

const LOG_PAD_MS = 5000

const METHODS = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE'] as const

export function FunctionConsole({ name }: Readonly<{ name: string }>) {
  const { t } = useTranslation('functions')
  const invoke = useInvokeFunction(name)
  const enqueue = useEnqueueInvocation(name)
  const [mode, setMode] = useState<'sync' | 'async'>('sync')
  const isAsync = mode === 'async'
  const pending = invoke.isPending || enqueue.isPending
  const [method, setMethod] = useState<string>('GET')
  const [path, setPath] = useState('/')
  const [headers, setHeaders] = useState('')
  const [body, setBody] = useState('')
  const [result, setResult] = useState<InvokeResult | null>(null)
  const [logWindow, setLogWindow] = useState({ from: '', to: '' })

  const onError = (err: Error) => {
    toast.add({
      title: t('console.failed', { message: err.message }),
      type: 'error',
    })
  }

  const guessedType = looksLikeJSON(body) ? 'application/json' : 'text/plain'

  const send = () => {
    if (isAsync) {
      enqueue.mutate(
        {
          method,
          path: path.trim() || '/',
          body,
          content_type: body.trim() === '' ? '' : guessedType,
        },
        { onError },
      )
      return
    }
    const input: InvokeInput = {
      method,
      path: path.trim() || '/',
      headers: parseHeaderLines(headers),
      body,
    }
    if (body.trim() !== '' && !('content-type' in lowerKeys(input.headers))) {
      input.headers['Content-Type'] = guessedType
    }
    const sentAt = Date.now()
    invoke.mutate(input, {
      onSuccess: (res) => {
        // Padded so lines written just around the call are included.
        setLogWindow({
          from: new Date(sentAt - LOG_PAD_MS).toISOString(),
          to: new Date(Date.now() + LOG_PAD_MS).toISOString(),
        })
        setResult(res)
      },
      onError,
    })
  }

  return (
    <div className="space-y-4">
      <SegmentedControl
        aria-label={t('console.mode')}
        value={mode}
        onValueChange={setMode}
        options={[
          { value: 'sync', label: t('console.modeSync') },
          { value: 'async', label: t('console.modeAsync') },
        ]}
        className="sm:max-w-md"
      />
      <div className="grid gap-3 sm:grid-cols-[8rem_1fr]">
        <div className="space-y-1.5">
          <Label htmlFor="fn-console-method">{t('console.method')}</Label>
          <Select<string>
            value={method}
            onValueChange={(v) => setMethod(v ?? 'GET')}
          >
            <SelectTrigger id="fn-console-method" className="w-full">
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {METHODS.map((m) => (
                <SelectItem key={m} value={m}>
                  {m}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="fn-console-path">{t('console.path')}</Label>
          <Input
            id="fn-console-path"
            value={path}
            onChange={(e) => {
              setPath(e.target.value)
            }}
            className="font-mono"
          />
        </div>
      </div>
      <div className="grid gap-3 md:grid-cols-2">
        <div className="space-y-1.5">
          <Label htmlFor="fn-console-headers">{t('console.headers')}</Label>
          <Textarea
            id="fn-console-headers"
            value={headers}
            rows={4}
            placeholder={t('console.headersPlaceholder')}
            disabled={isAsync}
            aria-describedby={isAsync ? 'fn-console-headers-note' : undefined}
            onChange={(e) => {
              setHeaders(e.target.value)
            }}
            className="font-mono text-xs"
          />
          {isAsync ? (
            <p
              id="fn-console-headers-note"
              className="text-xs text-muted-foreground"
            >
              {t('console.headersAsync')}
            </p>
          ) : null}
        </div>
        <div className="space-y-1.5">
          <Label htmlFor="fn-console-body">{t('console.body')}</Label>
          <Textarea
            id="fn-console-body"
            value={body}
            rows={4}
            placeholder={t('console.bodyPlaceholder')}
            onChange={(e) => {
              setBody(e.target.value)
            }}
            className="font-mono text-xs"
          />
        </div>
      </div>
      <Button onClick={send} disabled={pending}>
        <SendGlassIcon className="size-5" aria-hidden="true" />
        {pending
          ? t('console.sending')
          : t(isAsync ? 'console.queue' : 'console.send')}
      </Button>
      {invoke.isPending ? (
        <p className="text-sm text-muted-foreground" role="status">
          {t('console.wakeHint')}
        </p>
      ) : null}
      {!isAsync && result ? <ConsoleResult result={result} /> : null}
      {!isAsync && result && result.status >= 400 ? (
        <Link
          to="/apps/$name/logs"
          params={{ name }}
          search={{ tab: 'search', ...logWindow }}
          className="inline-flex items-center gap-1 text-sm text-primary hover:underline"
        >
          <ScrollGlassIcon className="size-5" aria-hidden="true" />
          {t('observe.openLogs')}
        </Link>
      ) : null}
      {isAsync && enqueue.data ? (
        <Suspense fallback={null}>
          <AsyncCallStatus
            key={enqueue.data.id}
            name={name}
            call={enqueue.data}
          />
        </Suspense>
      ) : null}
    </div>
  )
}

function looksLikeJSON(text: string): boolean {
  try {
    JSON.parse(text)
    return true
  } catch {
    return false
  }
}

function lowerKeys(h: Record<string, string>): Record<string, string> {
  return Object.fromEntries(
    Object.entries(h).map(([k, v]) => [k.toLowerCase(), v]),
  )
}

function ConsoleResult({ result }: Readonly<{ result: InvokeResult }>) {
  const { t } = useTranslation('functions')
  const tone =
    result.status >= 500
      ? 'danger'
      : result.status >= 400
        ? 'warning'
        : 'success'
  return (
    <section
      className="space-y-3 rounded-lg border p-4"
      aria-label={t('console.result')}
    >
      <div className="flex flex-wrap items-center gap-2">
        <StatusPill tone={tone} label={String(result.status)} />
        <span className="tabular-nums text-sm">
          {formatDuration(result.duration_ms)}
        </span>
        <StatusPill
          tone={result.cold_start ? 'info' : 'neutral'}
          label={result.cold_start ? t('observe.coldYes') : t('console.warm')}
        />
        {result.input_stored ? (
          <span className="text-xs text-muted-foreground">
            {t('console.stored')}
          </span>
        ) : null}
      </div>
      <dl className="grid gap-x-4 gap-y-1 font-mono text-xs sm:grid-cols-[max-content_1fr]">
        {Object.entries(result.headers).map(([k, v]) => (
          <div key={k} className="contents">
            <dt className="text-muted-foreground">{k}</dt>
            <dd className="break-all">{v.join(', ')}</dd>
          </div>
        ))}
      </dl>
      <CodeBlock code={result.body} wrap />
      {result.body_truncated ? (
        <p className="text-xs text-muted-foreground">
          {t('console.truncated')}
        </p>
      ) : null}
    </section>
  )
}

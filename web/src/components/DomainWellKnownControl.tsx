import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import { Textarea } from '@/components/ui/textarea'
import { toastUndo } from '@/components/ui/toast'
import {
  WELL_KNOWN_KINDS,
  useDomainWellKnown,
  useSaveDomainWellKnown,
  type WellKnownKind,
} from '../queries/domainWellKnown'
import { SettingSummary } from './domains/SettingSummary'
import { LoadError } from './LoadError'

// A starting point for an empty file; security.txt expires in six months.
function starter(kind: WellKnownKind, domain: string): string {
  if (kind === 'security.txt') {
    const expires = new Date()
    expires.setUTCMonth(expires.getUTCMonth() + 6)
    return `Contact: mailto:security@${domain}\nExpires: ${expires.toISOString().slice(0, 10)}T00:00:00Z\n`
  }
  return kind === 'assetlinks.json' ? '[]\n' : '{\n  "applinks": {}\n}\n'
}

// Public files served by the ingress on this domain, without touching the app.
export function DomainWellKnownControl({
  appName,
  domain,
}: {
  appName: string
  domain: string
}) {
  const { data, isLoading, isError, error, refetch } = useDomainWellKnown(
    appName,
    domain,
  )
  const save = useSaveDomainWellKnown(appName, domain)
  const { t } = useTranslation('domains')
  const { t: tc } = useTranslation('common')
  const [open, setOpen] = useState(false)
  const [kind, setKind] = useState<WellKnownKind>('security.txt')
  const [draft, setDraft] = useState<string | null>(null)

  if (isLoading) {
    return <Skeleton className="h-7 w-full" aria-hidden="true" />
  }

  // Without the current files, a save from the starter could overwrite one.
  if (isError && !data) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }

  const files = data?.files ?? []
  const current = files.find((f) => f.kind === kind)
  const content = draft ?? current?.content ?? starter(kind, domain)
  const expired = files.some((f) => f.expired)

  function remove() {
    if (!current) return
    const previous = current.content
    save.mutate(
      { kind, content: null },
      {
        onSuccess: () => {
          setDraft(null)
          toastUndo({
            title: t('wellKnown.removed', { file: kind }),
            undoLabel: tc('undo.action'),
            onCommit: () => {},
            onUndo: () => save.mutate({ kind, content: previous }),
          })
        },
      },
    )
  }

  return (
    <SettingSummary
      status={
        <>
          <Badge
            variant={files.length > 0 ? 'success' : 'muted'}
            className="shrink-0"
          >
            {files.length > 0
              ? t('wellKnown.served', { count: files.length })
              : t('wellKnown.none')}
          </Badge>
          {expired ? (
            <Badge variant="destructive" className="shrink-0">
              {t('wellKnown.expired')}
            </Badge>
          ) : null}
        </>
      }
      summary={files.map((f) => f.kind).join(', ') || undefined}
      editLabel={files.length > 0 ? t('wellKnown.manage') : t('wellKnown.add')}
      closeLabel={t('wellKnown.hide')}
      editing={open}
      onEditingChange={setOpen}
    >
      <form
        className="mt-3 space-y-3"
        onSubmit={(e) => {
          e.preventDefault()
          save.mutate({ kind, content }, { onSuccess: () => setDraft(null) })
        }}
      >
        <Field>
          <FieldLabel htmlFor={`well-known-kind-${domain}`}>
            {t('wellKnown.file')}
          </FieldLabel>
          <Select
            value={kind}
            onValueChange={(value) => {
              setKind(value as WellKnownKind)
              setDraft(null)
              save.reset()
            }}
          >
            <SelectTrigger id={`well-known-kind-${domain}`}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              {WELL_KNOWN_KINDS.map((k) => (
                <SelectItem key={k} value={k}>
                  {k}
                </SelectItem>
              ))}
            </SelectContent>
          </Select>
        </Field>
        <Field>
          <FieldLabel htmlFor={`well-known-content-${domain}`}>
            {t('wellKnown.content')}
          </FieldLabel>
          <Textarea
            id={`well-known-content-${domain}`}
            value={content}
            onChange={(e) => setDraft(e.target.value)}
            disabled={save.isPending}
            rows={6}
            spellCheck={false}
            className="font-mono text-xs"
          />
          <FieldDescription>{t('wellKnown.publicNote')}</FieldDescription>
        </Field>
        {current ? (
          <a
            href={current.url}
            target="_blank"
            rel="noreferrer"
            className="block break-all text-xs underline"
          >
            {current.url}
          </a>
        ) : null}
        {save.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{save.error.message}</AlertDescription>
          </Alert>
        ) : null}
        <div className="flex gap-2">
          <Button type="submit" size="sm" disabled={save.isPending || !content}>
            {t('wellKnown.save')}
          </Button>
          {current ? (
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={save.isPending}
              onClick={remove}
            >
              {t('wellKnown.remove')}
            </Button>
          ) : null}
        </div>
      </form>
    </SettingSummary>
  )
}

// ref: 5177771ac1d4

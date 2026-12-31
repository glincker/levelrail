import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { FileCodeGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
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
import { formatSize } from '@/lib/format'
import {
  DOMAIN_ERROR_PAGE_STATUS_CODES,
  useClearDomainErrorPage,
  useDomainErrorPages,
  useSetDomainErrorPage,
} from '../queries/domainErrorPages'
import { LoadError } from './LoadError'
import { SettingSummary } from './domains/SettingSummary'
import { EnforcedBadge, EnforcementNote } from './domains/EnforcementGate'

// Replace Caddy's bare default error text (or whatever the backend
// itself returned) with an operator's own HTML for one of a fixed set
// of status codes, enforced by the embedded Caddy ingress
// (internal/reconcile/ingress) on the next reconcile pass. Collapsed by
// default the same way DomainRedirectControl/DomainWafControl are: a
// status badge plus a toggle, expanding into the list of currently
// configured pages and a form to add another.
export function DomainErrorPagesControl({
  appName,
  domain,
}: {
  appName: string
  domain: string
}) {
  const { data, isLoading, error, refetch } = useDomainErrorPages(
    appName,
    domain,
  )
  const [open, setOpen] = useState(false)
  const [draftCode, setDraftCode] = useState<string | null>(null)
  const [draftBody, setDraftBody] = useState('')
  const { t } = useTranslation('domains')
  const { t: tc } = useTranslation('common')
  const setPage = useSetDomainErrorPage(appName, domain)
  const clearPage = useClearDomainErrorPage(appName, domain)

  if (isLoading) {
    return (
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-muted/30 p-3"
        aria-hidden="true"
      >
        <Skeleton className="h-5 w-32 rounded-full" />
        <Skeleton className="h-7 w-32" />
      </div>
    )
  }

  if (!data && error) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }

  const pages = data?.pages ?? []
  const configuredCodes = new Set(pages.map((p) => p.status_code))
  const availableCodes = DOMAIN_ERROR_PAGE_STATUS_CODES.filter(
    (code) => !configuredCodes.has(code),
  )
  const active = pages.length > 0

  function handleRemove(page: { status_code: number; body: string }) {
    clearPage.mutate(page.status_code, {
      onSuccess: () => {
        toastUndo({
          title: t('errorPages.removed', { code: page.status_code }),
          undoLabel: tc('undo.action'),
          onCommit: () => {},
          onUndo: () =>
            setPage.mutate({
              status_code: page.status_code,
              body: page.body,
            }),
        })
      },
    })
  }

  function handleAdd(e: React.FormEvent) {
    e.preventDefault()
    if (!draftCode) return
    setPage.mutate(
      { status_code: Number.parseInt(draftCode, 10), body: draftBody },
      {
        onSuccess: () => {
          setDraftCode(null)
          setDraftBody('')
        },
      },
    )
  }

  return (
    <SettingSummary
      status={
        active ? (
          <EnforcedBadge domain={domain} control="error_pages">
            <Badge variant="success" className="shrink-0">
              <FileCodeGlassIcon className="size-4.5" />
              {t('errorPageControl.customPages', { count: pages.length })}
            </Badge>
          </EnforcedBadge>
        ) : (
          <Badge variant="muted" className="shrink-0">
            <FileCodeGlassIcon className="size-4.5" />
            {t('errorPageControl.none')}
          </Badge>
        )
      }
      summary={active ? pages.map((p) => p.status_code).join(', ') : undefined}
      note={
        <EnforcementNote
          domain={domain}
          control="error_pages"
          active={active}
        />
      }
      editLabel={
        active ? t('errorPageControl.manage') : t('errorPageControl.add')
      }
      closeLabel={t('errorPageControl.hide')}
      editing={open}
      onEditingChange={setOpen}
    >
      <div className="mt-3 space-y-3">
        {pages.map((page) => (
          <div
            key={page.status_code}
            className="flex items-center justify-between gap-2 rounded border border-border bg-background px-2.5 py-1.5"
          >
            <span className="font-mono text-xs">
              {page.status_code} · {formatSize(page.body.length)}
            </span>
            <Button
              type="button"
              variant="outline"
              size="sm"
              disabled={clearPage.isPending}
              onClick={() => handleRemove(page)}
            >
              {t('errorPageControl.remove')}
            </Button>
          </div>
        ))}

        {availableCodes.length > 0 ? (
          <form onSubmit={handleAdd} className="space-y-3">
            <Field>
              <FieldLabel htmlFor={`error-page-code-${domain}`}>
                {t('errorPageControl.statusCode')}
              </FieldLabel>
              <Select
                value={draftCode ?? undefined}
                onValueChange={(value) => setDraftCode(value)}
                disabled={setPage.isPending}
              >
                <SelectTrigger id={`error-page-code-${domain}`}>
                  <SelectValue placeholder={t('errorPageControl.chooseCode')} />
                </SelectTrigger>
                <SelectContent>
                  {availableCodes.map((code) => (
                    <SelectItem key={code} value={String(code)}>
                      {code}
                    </SelectItem>
                  ))}
                </SelectContent>
              </Select>
            </Field>

            <Field>
              <FieldLabel htmlFor={`error-page-body-${domain}`}>
                {t('errorPageControl.html')}
              </FieldLabel>
              <Textarea
                id={`error-page-body-${domain}`}
                value={draftBody}
                onChange={(e) => setDraftBody(e.target.value)}
                disabled={setPage.isPending}
                placeholder="<html>...</html>"
                rows={5}
              />
              <FieldDescription>
                {t('errorPageControl.htmlHint')}
              </FieldDescription>
            </Field>

            {setPage.isError ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription>{setPage.error.message}</AlertDescription>
              </Alert>
            ) : null}
            {clearPage.isError ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription>{clearPage.error.message}</AlertDescription>
              </Alert>
            ) : null}

            <Button
              type="submit"
              size="sm"
              disabled={
                setPage.isPending || !draftCode || draftBody.length === 0
              }
            >
              {setPage.isPending
                ? t('errorPageControl.saving')
                : t('errorPageControl.save')}
            </Button>
          </form>
        ) : null}
      </div>
    </SettingSummary>
  )
}

import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { SignpostGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { Skeleton } from '@/components/ui/skeleton'
import {
  useClearDomainRedirect,
  useDomainRedirect,
  useSetDomainRedirect,
  type SetDomainRedirectRequest,
} from '../queries/domainRedirect'
import { LoadError } from './LoadError'
import { SettingSummary } from './domains/SettingSummary'
import { EnforcedBadge, EnforcementNote } from './domains/EnforcementGate'

// Redirect one already-saved domain to a target URL, enforced by the
// embedded Caddy ingress on the next reconcile pass
// (internal/reconcile/ingress). Collapsed by default the same way
// DomainWafControl is: a status badge plus a toggle, expanding into a
// form for the target URL and the permanent/temporary choice. If the
// same domain also has maintenance mode enabled, maintenance mode takes
// precedence server-side and this redirect does not apply; this control
// does not itself warn about that combination, since DomainMaintenanceControl
// already sits right above it in DomainEditor and makes that state visible.
export function DomainRedirectControl({
  appName,
  domain,
}: {
  appName: string
  domain: string
}) {
  const {
    data: redirect,
    isLoading,
    error,
    refetch,
  } = useDomainRedirect(appName, domain)
  const { t } = useTranslation('domains')
  const [open, setOpen] = useState(false)
  const [confirmRemove, setConfirmRemove] = useState(false)
  const [targetURL, setTargetURL] = useState<string | null>(null)
  const [statusCode, setStatusCode] = useState<string | null>(null)
  const setRedirect = useSetDomainRedirect(appName, domain)
  const clearRedirect = useClearDomainRedirect(appName, domain)

  if (isLoading) {
    return (
      <div
        className="flex flex-wrap items-center justify-between gap-2 rounded-md border border-border bg-muted/30 p-3"
        aria-hidden="true"
      >
        <Skeleton className="h-5 w-28 rounded-full" />
        <Skeleton className="h-7 w-32" />
      </div>
    )
  }

  if (!redirect && error) {
    return <LoadError error={error} onRetry={() => void refetch()} />
  }

  const active = redirect?.enabled ?? false
  const effectiveTargetURL = targetURL ?? redirect?.target_url ?? ''
  const effectiveStatusCode = statusCode ?? String(redirect?.status_code ?? 301)
  const pending = setRedirect.isPending || clearRedirect.isPending

  function handleSubmit(e: React.FormEvent) {
    e.preventDefault()
    const req: SetDomainRedirectRequest = {
      target_url: effectiveTargetURL,
      status_code: Number.parseInt(effectiveStatusCode, 10),
    }
    setRedirect.mutate(req)
  }

  return (
    <SettingSummary
      status={
        active ? (
          <EnforcedBadge domain={domain} control="redirect">
            <Badge variant="success" className="shrink-0">
              <SignpostGlassIcon className="size-4.5" />
              {t('redirectControl.redirectingTo', {
                url: redirect?.target_url,
              })}
            </Badge>
          </EnforcedBadge>
        ) : (
          <Badge variant="muted" className="shrink-0">
            <SignpostGlassIcon className="size-4.5" />
            {t('redirectControl.none')}
          </Badge>
        )
      }
      summary={active ? String(redirect?.status_code ?? 301) : undefined}
      note={
        <EnforcementNote domain={domain} control="redirect" active={active} />
      }
      editLabel={
        active ? t('redirectControl.manage') : t('redirectControl.add')
      }
      closeLabel={t('redirectControl.hide')}
      editing={open}
      onEditingChange={setOpen}
    >
      <form
        onSubmit={(e) => {
          handleSubmit(e)
        }}
        className="mt-3 space-y-3"
      >
        <Field>
          <FieldLabel htmlFor={`redirect-target-${domain}`}>
            {t('redirectControl.targetUrl')}
          </FieldLabel>
          <Input
            id={`redirect-target-${domain}`}
            type="url"
            value={effectiveTargetURL}
            onChange={(e) => setTargetURL(e.target.value)}
            disabled={pending}
            placeholder="https://example.com"
          />
          <FieldDescription>
            {t('redirectControl.targetHint', { domain })}
          </FieldDescription>
        </Field>

        <Field>
          <FieldLabel htmlFor={`redirect-status-${domain}`}>
            {t('redirectControl.type')}
          </FieldLabel>
          <Select
            value={effectiveStatusCode}
            onValueChange={(value) => setStatusCode(value)}
            disabled={pending}
          >
            <SelectTrigger id={`redirect-status-${domain}`}>
              <SelectValue />
            </SelectTrigger>
            <SelectContent>
              <SelectItem value="301">
                {t('redirectControl.permanent')}
              </SelectItem>
              <SelectItem value="302">
                {t('redirectControl.temporary')}
              </SelectItem>
            </SelectContent>
          </Select>
          <FieldDescription>
            {effectiveStatusCode === '301'
              ? t('redirectControl.permanentHint')
              : t('redirectControl.temporaryHint')}
          </FieldDescription>
        </Field>

        {setRedirect.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{setRedirect.error.message}</AlertDescription>
          </Alert>
        ) : null}
        {clearRedirect.isError ? (
          <Alert variant="destructive">
            <TriangleAlertGlassIcon
              className="text-tone-warning"
              size="1.7em"
            />
            <AlertDescription>{clearRedirect.error.message}</AlertDescription>
          </Alert>
        ) : null}

        <div className="flex items-center gap-2">
          <Button
            type="submit"
            size="sm"
            disabled={pending || effectiveTargetURL.length === 0}
          >
            {setRedirect.isPending
              ? t('redirectControl.saving')
              : t('redirectControl.save')}
          </Button>
          {active ? (
            <Button
              type="button"
              size="sm"
              variant="outline"
              disabled={pending}
              onClick={() => setConfirmRemove(true)}
            >
              {clearRedirect.isPending
                ? t('redirectControl.removing')
                : t('redirectControl.remove')}
            </Button>
          ) : null}
        </div>
      </form>
      <ConfirmDialog
        open={confirmRemove}
        onOpenChange={setConfirmRemove}
        title={t('redirectControl.removeTitle', { domain })}
        description={t('redirectControl.removeBody', {
          url: redirect?.target_url,
        })}
        confirmLabel={t('redirectControl.remove')}
        pendingLabel={t('redirectControl.removing')}
        tone="destructive"
        pending={clearRedirect.isPending}
        error={clearRedirect.error?.message ?? null}
        onConfirm={() => {
          clearRedirect.mutate(undefined, {
            onSuccess: () => {
              setConfirmRemove(false)
              setTargetURL(null)
              setStatusCode(null)
            },
          })
        }}
      />
    </SettingSummary>
  )
}

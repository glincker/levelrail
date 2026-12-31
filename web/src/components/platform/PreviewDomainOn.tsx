import { LoadError } from '@/components/LoadError'
import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { Badge } from '@/components/ui/badge'
import { Button, buttonVariants } from '@/components/ui/button'
import { ConfirmDialog } from '@/components/ui/confirm-dialog'
import { Label } from '@/components/ui/label'
import { NativeSelect } from '@/components/ui/native-select'
import { toast } from '@/components/ui/toast'
import {
  useRuntimeSettings,
  useSetRuntimeSetting,
} from '../../queries/runtimeSettings'
import {
  useDisablePreviewDomain,
  usePreviewDomainSetup,
  previewDomainKeys,
  type PreviewCertState,
  type PreviewDomainStatus,
  type PreviewNameStyle,
} from '../../queries/previewDomain'

const STYLE_KEY = 'previews.domain_name_style'
const STYLES: readonly PreviewNameStyle[] = ['pr', 'branch', 'readable']
const CERT_VARIANT: Record<
  PreviewCertState,
  'success' | 'destructive' | 'muted'
> = {
  ok: 'success',
  failing: 'destructive',
  unknown: 'muted',
  not_applicable: 'muted',
}

// Client-side sample only: the server picks the real name per preview.
function exampleName(style: PreviewNameStyle, domain: string): string {
  const label = {
    pr: 'myapp-pr-12',
    branch: 'myapp-feature-login',
    readable: 'myapp-calm-otter',
  }[style]
  return `${label}.${domain}`
}

function isStyle(v: unknown): v is PreviewNameStyle {
  return v === 'pr' || v === 'branch' || v === 'readable'
}

// Highest priority first: only one step is offered as a button.
const BUTTON_STEPS = [
  'connect_provider',
  'create_wildcard',
  'retry_certificate',
] as const

// The record fix is a confirmed setup, which never replaces a record. A certificate problem is
// only re-read: forcing a new order would run into CA rate limits.
function NextStep({
  status,
  canEdit,
}: {
  status: PreviewDomainStatus
  canEdit: boolean
}) {
  const { t } = useTranslation('previewDomain')
  const setup = usePreviewDomainSetup()
  const queryClient = useQueryClient()
  const step = BUTTON_STEPS.find((id) =>
    status.next_steps?.some((s) => s.id === id),
  )
  if (!step) return null
  if (step === 'connect_provider') {
    return (
      <Link to="/settings/platform/dns-providers" className={buttonVariants()}>
        {t('noCredential.action')}
      </Link>
    )
  }
  if (step === 'retry_certificate') {
    return (
      <div className="space-y-1">
        <p className="text-sm break-words text-muted-foreground">
          {status.next_steps?.find((s) => s.id === step)?.action}
        </p>
        <Button
          type="button"
          variant="outline"
          onClick={() => {
            void queryClient.invalidateQueries({
              queryKey: previewDomainKeys.status(),
            })
          }}
        >
          {t('on.checkAgain')}
        </Button>
      </div>
    )
  }
  const failure = setup.isError
    ? setup.error.message
    : setup.data && setup.data.status !== 200
      ? (setup.data.body.dns.message ?? t('dryRun.failed'))
      : null
  return (
    <div className="space-y-1">
      <Button
        type="button"
        disabled={!canEdit || setup.isPending}
        onClick={() => {
          setup.mutate(
            { domain: status.domain, confirm: true, replace: false },
            {
              onSuccess: (out) => {
                if (out.status === 200) {
                  toast.add({ title: t('on.requested'), type: 'success' })
                }
              },
            },
          )
        }}
      >
        {t('on.createWildcard')}
      </Button>
      {failure ? (
        <p className="text-sm text-tone-danger" role="alert">
          {failure}
        </p>
      ) : null}
    </div>
  )
}

export function PreviewDomainOn({
  status,
  canEdit,
}: {
  status: PreviewDomainStatus
  canEdit: boolean
}) {
  const { t } = useTranslation('previewDomain')
  const settings = useRuntimeSettings([STYLE_KEY])
  const setSetting = useSetRuntimeSetting()
  const disable = useDisablePreviewDomain()
  const [confirmOff, setConfirmOff] = useState(false)
  const saved = settings.data?.settings.find((s) => s.key === STYLE_KEY)?.value
  const style: PreviewNameStyle = isStyle(saved) ? saved : 'pr'

  function changeStyle(next: PreviewNameStyle) {
    setSetting.mutate(
      { key: STYLE_KEY, value: next },
      {
        onSuccess: () => {
          toast.add({ title: t('on.styleSaved'), type: 'success' })
        },
      },
    )
  }

  return (
    <div className="space-y-3">
      <dl className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-[auto_1fr]">
        <dt className="text-muted-foreground">{t('on.domain')}</dt>
        <dd className="font-mono">{status.domain}</dd>
        <dt className="text-muted-foreground">{t('on.wildcard')}</dt>
        <dd className="font-mono">
          {status.wildcard_record ? (
            t('on.wildcardOk', {
              name: `*.${status.domain}`,
              value: status.record_value ?? '',
            })
          ) : (
            <span className="font-sans text-tone-danger">
              {t('on.wildcardMissing')}
            </span>
          )}
        </dd>
        <dt className="text-muted-foreground">{t('on.certificate')}</dt>
        <dd>
          <Badge variant={CERT_VARIANT[status.certificate]}>
            {t(`on.cert.${status.certificate}`)}
          </Badge>
        </dd>
      </dl>
      {status.private_target && status.private_ip_mode === 'warn' ? (
        <p className="text-sm text-tone-warning" role="status">
          {t('on.privateWarn')}
        </p>
      ) : null}
      <NextStep status={status} canEdit={canEdit} />
      <div className="flex flex-wrap items-center gap-x-4 gap-y-2">
        <Label htmlFor="preview-name-style">{t('on.nameStyle')}</Label>
        <NativeSelect
          id="preview-name-style"
          value={style}
          disabled={!canEdit || setSetting.isPending}
          onChange={(e) => {
            const v = e.target.value
            if (isStyle(v)) changeStyle(v)
          }}
        >
          {STYLES.map((s) => (
            <option key={s} value={s}>
              {t(`on.style.${s}`)}
            </option>
          ))}
        </NativeSelect>
        <p className="text-sm text-muted-foreground">
          {t('on.example')}:{' '}
          <span className="font-mono text-foreground">
            {exampleName(style, status.domain)}
          </span>
        </p>
      </div>
      {settings.isError && !settings.data ? (
        <LoadError
          error={settings.error}
          onRetry={() => void settings.refetch()}
        />
      ) : null}
      {setSetting.isError ? (
        <p className="text-sm text-tone-danger" role="alert">
          {setSetting.error.message}
        </p>
      ) : null}
      <div>
        <Button
          type="button"
          variant="outline"
          disabled={!canEdit}
          onClick={() => {
            setConfirmOff(true)
          }}
        >
          {t('on.turnOff')}
        </Button>
      </div>
      <ConfirmDialog
        open={confirmOff}
        onOpenChange={setConfirmOff}
        title={t('on.turnOffTitle')}
        description={t('on.turnOffBody')}
        confirmLabel={t('on.turnOffConfirm')}
        cancelLabel={t('cancel')}
        tone="destructive"
        pending={disable.isPending}
        error={disable.isError ? disable.error.message : null}
        onConfirm={() => {
          disable.mutate(undefined, {
            onSuccess: () => {
              setConfirmOff(false)
            },
          })
        }}
      />
    </div>
  )
}

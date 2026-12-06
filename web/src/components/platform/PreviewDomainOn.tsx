import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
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
      {status.next_actions.length > 0 && status.certificate !== 'ok' ? (
        <ul className="list-disc space-y-0.5 pl-5 text-sm text-muted-foreground">
          {status.next_actions.map((a) => (
            <li key={a}>{a}</li>
          ))}
        </ul>
      ) : null}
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

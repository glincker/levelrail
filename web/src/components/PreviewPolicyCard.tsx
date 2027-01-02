import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { isHiddenError } from '@/lib/attentionIncomplete'
import { LoadError } from '@/components/LoadError'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import { SlidersHorizontalGlassIcon } from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { Switch } from '@/components/ui/switch'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import { toast } from '@/components/ui/toast'
import { InfoTip, SkeletonLine } from './kit'
import { useGitSource } from '../queries/gitSources'
import { useImageStatus } from '../queries/dockerIntegration'
import { usePreviewPolicy, useSetPreviewPolicy } from '../queries/previewPolicy'
import { PreviewMigrateFields } from './PreviewMigrateFields'
import { PreviewScopeFields } from './PreviewScopeFields'
import type { PreviewOnLimit, PreviewPolicy } from '../types/previewEnvironment'

const ON_LIMITS: readonly PreviewOnLimit[] = ['evict_oldest', 'reject', 'queue']

function UsageLine({
  label,
  live,
  cap,
}: {
  label: string
  live: number
  cap: number
}) {
  const { t } = useTranslation('previews')
  return (
    <div>
      <dt className="text-muted-foreground">{label}</dt>
      <dd className="font-medium text-foreground">
        {t('policy.usage', {
          live,
          cap: cap > 0 ? String(cap) : t('policy.noLimit'),
        })}
      </dd>
    </div>
  )
}

// PreviewPolicyCard edits the per-app preview policy (GET/PUT
// /api/v1/apps/{name}/preview-policy): what happens at the concurrency cap,
// whether fork pull requests may deploy, and how long a preview lives.
export function PreviewPolicyCard({ appName }: { appName: string }) {
  const { t } = useTranslation('previews')
  const gitSource = useGitSource(appName)
  const policy = usePreviewPolicy(appName)
  const imageStatus = useImageStatus(appName)

  if (!gitSource.data) {
    // 404 means no git source, so the card stays hidden.
    if (!gitSource.error || isHiddenError(gitSource.error)) return null
    return (
      <LoadError
        title={t('policy.title')}
        error={gitSource.error}
        onRetry={() => void gitSource.refetch()}
      />
    )
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <SlidersHorizontalGlassIcon className="size-5 text-muted-foreground" />
          {t('policy.title')}
          <InfoTip label={t('policy.aboutLabel')}>{t('policy.about')}</InfoTip>
        </CardTitle>
        <CardDescription>{t('policy.description')}</CardDescription>
      </CardHeader>
      <CardContent>
        {policy.isPending ? (
          <div className="space-y-2" aria-label={t('policy.loading')}>
            <SkeletonLine width="60%" />
            <SkeletonLine width="40%" />
          </div>
        ) : policy.isError ? (
          <p className="text-sm text-muted-foreground">
            {t('policy.unavailable')}
          </p>
        ) : (
          <PreviewPolicyForm
            key={`${policy.data.on_limit}:${policy.data.ttl_hours}:${policy.data.migrate_command}:${policy.data.migrate_timeout_seconds}:${policy.data.image_tag_template}:${policy.data.require_label}:${policy.data.exclude_services.join(',')}`}
            appName={appName}
            policy={policy.data}
            isImageApp={imageStatus.data?.source === 'registry'}
          />
        )}
      </CardContent>
    </Card>
  )
}

function PreviewPolicyForm({
  appName,
  policy,
  isImageApp,
}: {
  appName: string
  policy: PreviewPolicy
  isImageApp: boolean
}) {
  const setPolicy = useSetPreviewPolicy(appName)
  const t = useUntypedNamespaceT('previews')
  const [ttl, setTtl] = useState(String(policy.ttl_hours))
  const ttlValue = Number(ttl)
  const ttlValid = Number.isInteger(ttlValue) && ttlValue >= 0
  const ttlDirty = ttlValue !== policy.ttl_hours

  function save(update: Parameters<typeof setPolicy.mutate>[0], title: string) {
    setPolicy.mutate(update, {
      onSuccess: () => toast.add({ title, type: 'success' }),
      onError: (error) =>
        toast.add({
          title: t('policy.updateError'),
          description: error.message,
          type: 'error',
        }),
    })
  }

  return (
    <div className="space-y-5">
      <dl className="grid gap-x-6 gap-y-2 text-sm sm:grid-cols-2">
        <UsageLine
          label={t('policy.thisApp')}
          live={policy.live_count}
          cap={policy.max_per_app}
        />
        <UsageLine
          label={t('policy.allApps')}
          live={policy.live_total}
          cap={policy.max_total}
        />
      </dl>

      <div className="space-y-1.5">
        <Label htmlFor="preview-on-limit" className="flex items-center gap-1.5">
          {t('policy.onLimitLabel')}
          <InfoTip label={t('policy.onLimitAboutLabel')}>
            {t('policy.onLimitAbout')}
          </InfoTip>
        </Label>
        <Select
          value={policy.on_limit}
          onValueChange={(value) => {
            if (
              value === 'evict_oldest' ||
              value === 'reject' ||
              value === 'queue'
            ) {
              save({ on_limit: value }, t('policy.onLimitSaved'))
            }
          }}
        >
          <SelectTrigger
            id="preview-on-limit"
            className="w-full sm:w-72"
            disabled={setPolicy.isPending}
          >
            <SelectValue />
          </SelectTrigger>
          <SelectContent>
            {ON_LIMITS.map((key) => (
              <SelectItem key={key} value={key}>
                {t(`policy.onLimit.${key}`)}
              </SelectItem>
            ))}
          </SelectContent>
        </Select>
      </div>

      <div className="space-y-2">
        <div className="flex items-center justify-between gap-4">
          <div>
            <p className="flex items-center gap-1.5 text-sm font-medium text-foreground">
              {t('policy.forkTitle')}
              <InfoTip label={t('policy.forkAboutLabel')}>
                {t('policy.forkAbout')}
              </InfoTip>
            </p>
            <p className="text-sm text-muted-foreground">
              {t('policy.forkHint')}
            </p>
          </div>
          <Switch
            checked={policy.allow_fork_previews}
            disabled={setPolicy.isPending}
            onCheckedChange={(next) => {
              save(
                { allow_fork_previews: next },
                t(next ? 'policy.forkAllowed' : 'policy.forkNeedsApproval'),
              )
            }}
            aria-label={t('policy.forkTitle')}
          />
        </div>
        {policy.allow_fork_previews ? (
          <Alert variant="destructive">
            <AlertDescription>{t('policy.forkWarning')}</AlertDescription>
          </Alert>
        ) : null}
      </div>

      <div className="flex items-center justify-between gap-4">
        <div>
          <p className="text-sm font-medium text-foreground">
            {t('catchMail.label')}
          </p>
          <p
            id="preview-catch-mail-hint"
            className="text-sm text-muted-foreground"
          >
            {t('catchMail.hint')}
          </p>
        </div>
        <Switch
          checked={policy.catch_mail ?? false}
          disabled={setPolicy.isPending}
          onCheckedChange={(next) => {
            save(
              { catch_mail: next },
              t(next ? 'catchMail.on' : 'catchMail.off'),
            )
          }}
          aria-label={t('catchMail.label')}
          aria-describedby="preview-catch-mail-hint"
        />
      </div>

      <div className="space-y-1.5">
        <Label htmlFor="preview-ttl" className="flex items-center gap-1.5">
          {t('policy.ttlLabel')}
          <InfoTip label={t('policy.ttlAboutLabel')}>
            {t('policy.ttlAbout', { hours: policy.effective_ttl_hours })}
          </InfoTip>
        </Label>
        <div className="flex items-center gap-2">
          <Input
            id="preview-ttl"
            inputMode="numeric"
            className="w-28"
            value={ttl}
            onChange={(e) => {
              setTtl(e.target.value)
            }}
            aria-invalid={!ttlValid}
          />
          <Button
            size="sm"
            disabled={!ttlDirty || !ttlValid || setPolicy.isPending}
            onClick={() => {
              save({ ttl_hours: ttlValue }, t('policy.ttlSaved'))
            }}
          >
            {t('policy.save')}
          </Button>
        </div>
      </div>

      <PreviewScopeFields appName={appName} policy={policy} />

      <PreviewMigrateFields
        appName={appName}
        policy={policy}
        isImageApp={isImageApp}
      />
    </div>
  )
}

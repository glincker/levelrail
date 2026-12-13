import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { Card, CardContent } from '@/components/ui/card'
import { Switch } from '@/components/ui/switch'
import { ApiError } from '../../../lib/apiError'
import { useRiskyApprovals } from './useRiskyApprovals'

export function RiskyApprovalsSwitch({
  projectId,
}: Readonly<{ projectId: string }>) {
  const { t } = useTranslation('riskyApprovals')
  const {
    isPending,
    error,
    enabled,
    toggle,
    saving,
    saveError,
    refetch,
    conflicted,
  } = useRiskyApprovals(projectId)

  const denied = error instanceof ApiError && error.status === 403
  const deniedSave = saveError instanceof ApiError && saveError.status === 403

  let status: string | null = null
  if (isPending) status = t('loading')
  else if (denied) status = t('noPermission')
  else if (error) status = t('loadError')

  return (
    <Card>
      <CardContent className="flex flex-wrap items-center gap-x-4 gap-y-2 py-3">
        <label htmlFor="risky-approvals-switch" className="text-sm font-medium">
          {t('label')}
        </label>
        <Switch
          id="risky-approvals-switch"
          size="sm"
          checked={enabled}
          disabled={status !== null || saving}
          aria-describedby="risky-approvals-note"
          onCheckedChange={toggle}
        />
        <Link
          to="/approvals"
          className="text-xs text-primary underline underline-offset-2"
        >
          {t('pendingLink')}
        </Link>
        {status !== null && (
          <span
            role={error && !denied ? 'alert' : 'status'}
            className="text-xs text-muted-foreground"
          >
            {status}
          </span>
        )}
        {error && !denied && (
          <Button
            size="sm"
            variant="outline"
            onClick={() => {
              void refetch()
            }}
          >
            {t('retry')}
          </Button>
        )}
        {conflicted && (
          <span role="alert" className="text-xs text-muted-foreground">
            {t('conflict')}
          </span>
        )}
        {saveError && (
          <span role="alert" className="text-xs text-destructive">
            {deniedSave ? t('noPermission') : t('saveError')}
          </span>
        )}
        <p
          id="risky-approvals-note"
          className="basis-full text-xs text-muted-foreground"
        >
          {t('explainer')}
        </p>
      </CardContent>
    </Card>
  )
}

// ref: 74767bdffd99

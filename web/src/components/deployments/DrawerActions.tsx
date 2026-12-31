import type { ReactNode } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleStopGlassIcon,
  GitCompareGlassIcon,
  RefreshCwGlassIcon,
  RestoreGlassIcon,
  RocketGlassIcon,
  UndoGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Kbd } from '@/components/kit'
import type { Deployment } from '../../types/deployment'
import {
  cancelReason,
  promoteReason,
  redeployReason,
  rollbackReason,
} from '../../lib/deploymentReasons'
import type { DeploymentActionKind } from '../../hooks/useDeploymentActions'
import { ComparePreviousLink } from './ComparePreviousLink'

interface ActionButtonProps {
  label: string
  keyHint?: string
  icon: ReactNode
  reason: string
  onClick: () => void
}

function ActionButton({
  label,
  keyHint,
  icon,
  reason,
  onClick,
}: ActionButtonProps) {
  return (
    <Button
      variant="outline"
      size="sm"
      disabled={reason !== ''}
      title={reason || undefined}
      onClick={onClick}
    >
      {icon}
      {label}
      {keyHint && !reason && (
        <span className="hidden sm:inline">
          <Kbd keys={[keyHint]} />
        </span>
      )}
    </Button>
  )
}

export interface DrawerActionsProps {
  d: Deployment
  hasProject: boolean
  onAction: (kind: DeploymentActionKind, d: Deployment) => void
  onPromote: () => void
}

export function DrawerActions({
  d,
  hasProject,
  onAction,
  onPromote,
}: DrawerActionsProps) {
  const { t } = useTranslation('deployEvents')
  const rows: { label: string; reason: string }[] = [
    { label: t('drawerActions.rollback'), reason: rollbackReason(d) },
    { label: t('drawerActions.cancel'), reason: cancelReason(d) },
    { label: t('drawerActions.promote'), reason: promoteReason(d, hasProject) },
  ].filter((r) => r.reason !== '')
  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap gap-2">
        <ActionButton
          label={t('drawerActions.redeploy')}
          keyHint="r"
          icon={<RefreshCwGlassIcon size="1.4em" aria-hidden="true" />}
          reason={redeployReason(d)}
          onClick={() => {
            onAction('redeploy', d)
          }}
        />
        <ActionButton
          label={t('drawerActions.rollback')}
          keyHint="b"
          icon={<UndoGlassIcon size="1.4em" aria-hidden="true" />}
          reason={rollbackReason(d)}
          onClick={() => {
            onAction('rollback', d)
          }}
        />
        <Button
          variant="outline"
          size="sm"
          nativeButton={false}
          render={
            <Link
              to="/apps/$name/deploys/compare"
              params={{ name: d.app }}
              search={{ from: d.id }}
            />
          }
        >
          <GitCompareGlassIcon size="1.4em" aria-hidden="true" />
          {t('drawerActions.compare')}
        </Button>
        <ComparePreviousLink appName={d.app} deployId={d.id} />
        <Button
          variant="outline"
          size="sm"
          nativeButton={false}
          render={<Link to="/deploy-events/$id" params={{ id: d.id }} />}
        >
          <RestoreGlassIcon size="1.4em" aria-hidden="true" />
          {t('open')}
        </Button>
        <ActionButton
          label={t('drawerActions.promote')}
          icon={<RocketGlassIcon size="1.4em" aria-hidden="true" />}
          reason={promoteReason(d, hasProject)}
          onClick={onPromote}
        />
        <ActionButton
          label={t('drawerActions.cancel')}
          keyHint="c"
          icon={<CircleStopGlassIcon size="1.4em" aria-hidden="true" />}
          reason={cancelReason(d)}
          onClick={() => {
            onAction('cancel', d)
          }}
        />
      </div>
      {rows.length > 0 && (
        <ul className="flex flex-col gap-0.5 text-xs text-muted-foreground">
          {rows.map((r) => (
            <li key={r.label}>
              {r.label}: {r.reason}.
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

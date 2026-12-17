import { Summary } from '@/components/ui/summary'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { buttonVariants } from '@/components/ui/button'
import { CommandBlock } from '@/components/ui/code-block'
import type { HealthVerdict } from '../../lib/healthVerdict'
import type { AppHealthExplain } from '../../types/healthExplain'
import { FixButton } from '../settingsKit/FixButton'
import { logWindow } from './logWindow'
import type { HealthActions } from './useHealthActions'

/** The single next step for the verdict, or nothing when there is none. */
export function VerdictAction({
  app,
  verdict,
  explain,
  actions,
}: Readonly<{
  app: string
  verdict: HealthVerdict
  explain?: AppHealthExplain
  actions: HealthActions
}>) {
  const { t } = useTranslation('settingsKit')
  const { state } = verdict

  if (state === 'asleep' || state === 'stopped') {
    if (!actions.canDeploy) return <NoPermission />
    const kind = state === 'asleep' ? 'wake' : 'start'
    return (
      <FixButton
        primary
        label={t(`healthPage.action.${kind}`)}
        effect={t(`healthPage.action.${kind}Effect`)}
        active
        onFix={actions[kind]}
      />
    )
  }
  if (state !== 'failing' && state !== 'degraded') return null

  const next = explain?.next_step
  const { target, preset } = actions
  if (next?.kind === 'rollback' && target) {
    if (!actions.canDeploy) return <NoPermission />
    const label = t('healthPage.action.rollback', { id: target.deploy_id })
    const effect = t('healthPage.action.rollbackEffect', {
      image: target.image,
    })
    return (
      <FixButton
        primary
        label={label}
        effect={effect}
        active
        confirm={{
          title: t('healthPage.action.rollbackTitle', { app }),
          consequences: [effect],
        }}
        onFix={() => actions.rollback(target.deploy_id)}
      />
    )
  }
  if (next?.kind === 'apply_preset' && preset) {
    return (
      <FixButton
        primary
        label={t('healthPage.action.preset', { path: preset.path })}
        effect={t('healthPage.action.presetEffect', { path: preset.path })}
        active
        onFix={() => actions.setReadinessPath(preset.path)}
      />
    )
  }
  return (
    <Link
      to="/apps/$name/logs"
      params={{ name: app }}
      search={logWindow(verdict.since)}
      className={buttonVariants({ size: 'sm' })}
    >
      {t('healthPage.action.logs')}
    </Link>
  )
}

function NoPermission() {
  const { t } = useTranslation('settingsKit')
  return (
    <p className="max-w-56 text-xs text-muted-foreground">
      {t('healthPage.action.noPermission')}
    </p>
  )
}

/** The server's own command for the next step. */
export function VerdictCommand({
  explain,
}: Readonly<{ explain?: AppHealthExplain }>) {
  const { t } = useTranslation('settingsKit')
  const command = explain?.next_step.command
  if (!command) return null
  return (
    <details className="mt-3 text-sm">
      <Summary className="text-muted-foreground">
        {t('healthPage.verdict.cli')}
      </Summary>
      <div className="mt-2">
        <CommandBlock code={command} label={t('healthPage.verdict.cli')} wrap />
      </div>
    </details>
  )
}

// ref: f68d927c568e

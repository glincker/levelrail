import { LevelrailLoader } from '@/components/ui/levelrail-loader'
import { useState } from 'react'
import { useQueryClient } from '@tanstack/react-query'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import {
  CircleAlertGlassIcon,
  CircleCheckGlassIcon,
  ClockGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { useFileUnderProject } from '../../hooks/useDeployTemplateNow'
import { isHeld } from '../../lib/heldAction'
import { landingService } from '../../lib/templateLanding'
import {
  useDeployServiceTemplateNow,
  type ServiceTemplateListItem,
} from '../../queries/serviceTemplates'
import { recordRecentTemplate } from '../../queries/templateFavorites'
import { CreateProjectSelect } from '../projects/CreateProjectSelect'
import { TemplateLogoTile } from '../TemplateLogoTile'

export type BatchPhase = 'idle' | 'running' | 'done'

interface Progress {
  state: 'waiting' | 'installing' | 'done' | 'failed' | 'setup' | 'held'
  app?: string
  error?: string
}

function InstallingIcon({ className }: { className?: string }) {
  return <LevelrailLoader decorative className={className} />
}

const STATE_ICON = {
  waiting: { Icon: ClockGlassIcon, tone: 'text-muted-foreground' },
  installing: {
    Icon: InstallingIcon,
    tone: '',
  },
  done: { Icon: CircleCheckGlassIcon, tone: 'text-tone-success' },
  failed: { Icon: CircleAlertGlassIcon, tone: 'text-destructive' },
  held: { Icon: ClockGlassIcon, tone: 'text-tone-warning' },
  setup: { Icon: CircleAlertGlassIcon, tone: 'text-tone-warning' },
}

/** Installs several templates into one project, one at a time, with a status per row. */
export function TemplateBatchInstallDialog({
  open,
  templates,
  projectId,
  onProjectChange,
  onClose,
}: {
  open: boolean
  templates: ServiceTemplateListItem[]
  projectId: string | undefined
  onProjectChange: (projectId: string) => void
  onClose: (phase: BatchPhase) => void
}) {
  const { t } = useTranslation(['templates', 'common'])
  const queryClient = useQueryClient()
  const { mutateAsync } = useDeployServiceTemplateNow()
  const fileUnder = useFileUnderProject()
  const [phase, setPhase] = useState<BatchPhase>('idle')
  // Templates with required settings are never deployed blind.
  const [progress, setProgress] = useState<Record<string, Progress>>(() =>
    Object.fromEntries(
      templates.map((tpl) => [
        tpl.id,
        { state: tpl.requires_configuration ? 'setup' : 'waiting' },
      ]),
    ),
  )
  const rows = templates.map((tpl) => ({
    tpl,
    ...(progress[tpl.id] ?? { state: 'waiting' as const }),
  }))
  const pending = rows.filter(
    (r) => !['done', 'setup', 'held'].includes(r.state),
  )
  const done = rows.filter((r) => r.state === 'done').length

  const update = (id: string, next: Progress) => {
    setProgress((current) => ({ ...current, [id]: next }))
  }

  async function run() {
    setPhase('running')
    for (const { tpl } of pending) update(tpl.id, { state: 'waiting' })
    // Sequential on purpose: the server picks each app name against existing ones.
    for (const { tpl } of pending) {
      update(tpl.id, { state: 'installing' })
      try {
        const result = await mutateAsync(tpl.id)
        void recordRecentTemplate(queryClient, tpl.id)
        if (projectId) await fileUnder(result, projectId)
        update(tpl.id, {
          state: 'done',
          app: landingService(result)?.name ?? result.app_id,
        })
      } catch (error) {
        update(tpl.id, {
          state: isHeld(error) ? 'held' : 'failed',
          error: error instanceof Error ? error.message : undefined,
        })
      }
    }
    setPhase('done')
  }

  return (
    <ModalShell
      open={open}
      onOpenChange={(next) => {
        if (!next) onClose(phase)
      }}
      keepOpenOnOutsidePress
      size="md"
      title={t('batch.title')}
      subtitle={t('batch.subtitle')}
    >
      <div className="space-y-3">
        {phase === 'idle' ? (
          <CreateProjectSelect
            id="templates-batch-project"
            value={projectId}
            onChange={onProjectChange}
          />
        ) : null}
        <ul className="divide-y divide-border">
          {rows.map(({ tpl, state, app, error }) => {
            const { Icon, tone } = STATE_ICON[state]
            return (
              <li key={tpl.id} className="flex items-center gap-3 py-2">
                <TemplateLogoTile id={tpl.id} name={tpl.name} />
                <div className="min-w-0 flex-1">
                  <p className="font-medium">{tpl.name}</p>
                  {error ? (
                    <p
                      className={`break-words ${state === 'held' ? 'text-muted-foreground' : 'text-destructive'}`}
                    >
                      {error}
                    </p>
                  ) : null}
                </div>
                <span className="flex shrink-0 items-center gap-1.5">
                  <Icon className={`size-5 ${tone}`} aria-hidden="true" />
                  {t(`batch.state.${state}`)}
                </span>
                {state === 'setup' ? (
                  <Link
                    to="/templates/$id"
                    params={{ id: tpl.id }}
                    hash="template-deploy"
                    className="shrink-0 font-medium underline"
                  >
                    {t('batch.setUp')}
                  </Link>
                ) : null}
                {state === 'held' ? (
                  <Link
                    to="/approvals"
                    className="shrink-0 font-medium underline"
                  >
                    {t('common:held.link')}
                  </Link>
                ) : null}
                {app ? (
                  <Link
                    to="/apps/$name"
                    params={{ name: app }}
                    className="shrink-0 font-medium underline"
                  >
                    {t('batch.open')}
                  </Link>
                ) : null}
              </li>
            )
          })}
        </ul>
      </div>
      <ModalFooter
        status={
          <span role="status" aria-live="polite">
            {t('batch.summary', { done, total: rows.length })}
          </span>
        }
      >
        {phase === 'done' ? (
          <Button
            type="button"
            variant="outline"
            onClick={() => {
              onClose(phase)
            }}
          >
            {t('batch.done')}
          </Button>
        ) : null}
        {phase !== 'done' || pending.length > 0 ? (
          <Button
            type="button"
            disabled={phase === 'running' || pending.length === 0}
            onClick={() => {
              void run()
            }}
          >
            {phase === 'running'
              ? t('batch.installing')
              : phase === 'done'
                ? t('batch.retry')
                : t('batch.install')}
          </Button>
        ) : null}
      </ModalFooter>
    </ModalShell>
  )
}

// ref: e3914b63497d

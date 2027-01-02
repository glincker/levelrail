import { useState } from 'react'
import { useTranslation } from 'react-i18next'
import { ChevronDownGlassIcon, GitBranchGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Input } from '@/components/ui/input'
import { DeploySafetyOptions } from '../DeploySafetyOptions'
import { TryInSandbox } from '../sandboxEntry/TryInSandbox'
import { EMPTY_DEPLOY_SAFETY } from '../../lib/imageDigest'
import { normalizeImageInput } from '../../lib/imageInput'
import { imageRefProblem } from '../../lib/formChecks'
import { useFreezeBlocksDeploy } from '../../queries/deployFreeze'
import { useProtectedEnvironment } from '../../queries/environments'
import { useImageTagsOptional } from '../../queries/images'
import type { AppDetail } from '../../types/appDetail'
import { toast } from '@/components/ui/toast'
import {
  defaultScheduleWhen,
  validateScheduleAt,
  type ScheduleAtError,
} from '../../lib/scheduleAt'
import { useCreateScheduledDeploy } from '../../queries/scheduledDeploys'
import {
  ScheduleDeployField,
  type ScheduleDeployValue,
} from './ScheduleDeployField'
import { PendingChangesCard } from './PendingChangesCard'
import { ProtectedDeployNotice } from './ProtectedDeployNotice'
import { useDeployActions } from './useDeployActions'
import { PolicyOverrideNotice } from './PolicyOverrideNotice'
import { MigrationBlockedNotice } from './MigrationBlockedNotice'

const MAX_TAG_SUGGESTIONS = 6

// Replaces the tag of the current image so a suggested tag keeps its repository.
function withTag(current: string, tag: string): string {
  if (tag.includes('/') || tag.includes(':')) return tag
  const base = current.split('@')[0] ?? current
  const slash = base.lastIndexOf('/')
  const colon = base.lastIndexOf(':')
  const repo = colon > slash ? base.slice(0, colon) : base
  return `${repo}:${tag}`
}

export function ImageDeployPanel({
  app,
  onClose,
  onConnectRepo,
}: {
  app: AppDetail
  onClose: () => void
  onConnectRepo: () => void
}) {
  const { t } = useTranslation(['smartDeploy', 'formChecks'])
  const current = app.image.split('@')[0] ?? app.image
  const [image, setImage] = useState(current)
  const [error, setError] = useState('')
  const [safety, setSafety] = useState(EMPTY_DEPLOY_SAFETY)
  const [advancedOpen, setAdvancedOpen] = useState(false)
  const [ack, setAck] = useState(false)
  const tags = useImageTagsOptional(app.name)
  const protectedEnv = useProtectedEnvironment(app)
  const frozenWithoutReason = useFreezeBlocksDeploy(app.name, safety)
  const actions = useDeployActions({ appName: app.name, onDone: onClose })
  const createScheduled = useCreateScheduledDeploy(app.name)
  const [schedule, setSchedule] = useState<ScheduleDeployValue>(() => ({
    enabled: false,
    when: defaultScheduleWhen(Date.now()),
  }))
  const [scheduleError, setScheduleError] = useState<ScheduleAtError | null>(
    null,
  )
  const suggestions = (tags.data ?? []).slice(0, MAX_TAG_SUGGESTIONS)
  const scheduling = schedule.enabled
  const needsAck = protectedEnv?.protected === true && !ack && !scheduling

  const submit = () => {
    const value = normalizeImageInput(image.trim())
    if (!value) {
      setError(t('image.required'))
      return
    }
    const problem = imageRefProblem(value)
    if (problem) {
      setError(t(`formChecks:${problem}`))
      return
    }
    setError('')
    if (scheduling) {
      const { error: atError, iso } = validateScheduleAt(
        schedule.when,
        Date.now(),
      )
      setScheduleError(atError)
      if (atError) return
      createScheduled.mutate(
        { run_at: iso, image: value },
        {
          onSuccess: () => {
            toast.add({ title: t('schedule.toast.created'), type: 'success' })
            onClose()
          },
          onError: (e) => {
            toast.add({
              title: t('schedule.toast.failed'),
              description: e.message,
              type: 'error',
            })
          },
        },
      )
      return
    }
    actions.deployImage(value, { confirm: ack, pull: safety.pull })
  }

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <div className="space-y-1.5">
        <label htmlFor="smart-deploy-image" className="text-sm font-medium">
          {t('image.imageLabel')}
        </label>
        <Input
          id="smart-deploy-image"
          className="font-mono"
          value={image}
          placeholder={t('image.placeholder')}
          autoComplete="off"
          spellCheck={false}
          aria-invalid={error !== ''}
          onChange={(e) => {
            setImage(e.target.value)
          }}
          onBlur={() => {
            setImage(normalizeImageInput(image))
          }}
        />
        {error ? <p className="text-xs text-destructive">{error}</p> : null}
        <TryInSandbox image={image.trim()} />
      </div>

      {suggestions.length > 0 ? (
        <div className="space-y-1.5">
          <p className="text-xs font-medium text-muted-foreground">
            {t('image.suggestionsLabel')}
          </p>
          <div className="flex flex-wrap gap-1.5">
            {suggestions.map((s) => (
              <Button
                key={s.tag}
                type="button"
                size="sm"
                variant="outline"
                className="h-auto min-h-7 max-w-full min-w-0 py-1 font-mono whitespace-normal max-sm:h-auto max-sm:min-h-9"
                onClick={() => {
                  setImage(withTag(current, s.tag))
                }}
              >
                <span className="break-all">{s.tag.split(':').pop()}</span>
              </Button>
            ))}
          </div>
        </div>
      ) : null}

      {/* Long image refs in the diff must wrap, not widen the sheet. */}
      <div className="wrap-anywhere empty:hidden">
        <PendingChangesCard
          appName={app.name}
          image={image.trim() === current ? '' : image}
        />
      </div>

      <Collapsible
        open={advancedOpen || frozenWithoutReason}
        onOpenChange={setAdvancedOpen}
      >
        <CollapsibleTrigger
          render={<Button type="button" variant="outline" size="sm" />}
        >
          <ChevronDownGlassIcon className="size-5" aria-hidden="true" />
          {t('image.advanced')}
        </CollapsibleTrigger>
        <CollapsiblePanel>
          <DeploySafetyOptions
            appName={app.name}
            values={safety}
            onChange={setSafety}
          />
        </CollapsiblePanel>
      </Collapsible>

      <ScheduleDeployField
        value={schedule}
        error={scheduleError}
        onChange={(next) => {
          setSchedule(next)
          setScheduleError(null)
        }}
      />

      {protectedEnv?.protected && !scheduling ? (
        <ProtectedDeployNotice
          environmentName={protectedEnv.name}
          acknowledged={ack}
          onAcknowledgedChange={setAck}
        />
      ) : null}

      {app.node_offline && !scheduling ? (
        <p role="note" className="text-xs text-muted-foreground">
          {t('waiting.offline')}
        </p>
      ) : null}

      <MigrationBlockedNotice error={actions.imageError} />
      <PolicyOverrideNotice actions={actions} />

      <Button
        type="submit"
        className="w-full"
        disabled={
          actions.pending ||
          createScheduled.isPending ||
          needsAck ||
          (frozenWithoutReason && !scheduling)
        }
      >
        {scheduling
          ? createScheduled.isPending
            ? t('schedule.submitting')
            : t('schedule.submit')
          : actions.imagePending
            ? t('image.deploying')
            : t('image.deploy')}
      </Button>
      <Button
        type="button"
        variant="ghost"
        size="sm"
        className="w-full"
        onClick={onConnectRepo}
      >
        <GitBranchGlassIcon size="1.4em" aria-hidden="true" />
        {t('image.connectInstead')}
      </Button>
    </form>
  )
}

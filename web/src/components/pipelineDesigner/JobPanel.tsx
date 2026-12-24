import { useEffect, useRef, useState } from 'react'
import { useTranslation } from 'react-i18next'
import {
  ArrowDownGlassIcon,
  ArrowUpGlassIcon,
  TrashGlassIcon,
  XGlassIcon,
} from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import type { PipelineEditOp, PipelineGraphNode } from '../../types/pipelines'
import { TruncatedText } from '@/components/ui/TruncatedText'

// Only kinds that are valid without extra arguments.
const STEP_KINDS = [
  'run',
  'build',
  'deploy',
  'approval',
  'rollback',
  'release',
] as const

// Project and instance pipelines have no app, so only these kinds work.
const SCOPED_KINDS = ['run', 'approval', 'notify'] as const
const NOTIFY_WHEN = ['failure', 'always'] as const

type StepKind = (typeof STEP_KINDS)[number] | 'notify'

const ICON_BUTTON = 'size-7 shrink-0 p-0'

export default function JobPanel({
  node,
  jobs,
  stages,
  pending,
  notifyChannels,
  onOp,
  onRename,
  onRemove,
  onClose,
}: {
  node: PipelineGraphNode
  jobs: string[]
  stages: string[]
  pending: boolean
  /** Set for project and instance pipelines, which notify a channel. */
  notifyChannels?: { value: string; label: string }[]
  onOp: (op: PipelineEditOp) => void
  onRename: (to: string) => void
  onRemove: () => void
  onClose: () => void
}) {
  const { t } = useTranslation('pipelines')
  const [name, setName] = useState(node.key)
  const [kind, setKind] = useState<StepKind>('run')
  const [command, setCommand] = useState('')
  const [tag, setTag] = useState('')
  const [prerelease, setPrerelease] = useState(false)
  const [channel, setChannel] = useState('')
  const [message, setMessage] = useState('')
  const [when, setWhen] = useState<(typeof NOTIFY_WHEN)[number]>('failure')
  const kinds: readonly StepKind[] = notifyChannels ? SCOPED_KINDS : STEP_KINDS
  const incomplete =
    (kind === 'run' && command.trim() === '') ||
    (kind === 'notify' && (channel === '' || message.trim() === ''))
  const ref = useRef<HTMLDivElement>(null)
  useEffect(() => {
    ref.current?.focus()
  }, [])

  const job = node.key
  const steps = node.source_steps ?? node.steps
  const others = jobs.filter((j) => j !== job && !node.needs.includes(j))

  return (
    <div
      ref={ref}
      tabIndex={-1}
      role="group"
      aria-label={t('designer.panel', { name: job })}
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          e.stopPropagation()
          onClose()
        }
      }}
      className="flex w-full min-w-0 flex-col gap-2 rounded-md border border-border bg-card p-2.5 text-sm outline-none focus-visible:ring-2 focus-visible:ring-ring"
    >
      <form
        className="flex items-center gap-1.5"
        onSubmit={(e) => {
          e.preventDefault()
          if (name.trim() && name.trim() !== job) {
            onRename(name.trim())
          }
        }}
      >
        <Input
          aria-label={t('designer.jobName')}
          value={name}
          onChange={(e) => setName(e.target.value)}
          className="min-w-0 flex-1"
        />
        <Button
          type="submit"
          size="sm"
          variant="outline"
          disabled={pending || name.trim() === '' || name.trim() === job}
        >
          {t('designer.rename')}
        </Button>
        <Button
          type="button"
          size="sm"
          variant="ghost"
          className={ICON_BUTTON}
          aria-label={t('designer.close')}
          onClick={onClose}
        >
          <XGlassIcon size="1.2em" aria-hidden="true" />
        </Button>
      </form>

      {stages.length > 0 ? (
        <NativeSelect
          aria-label={t('definitionGraph.stage')}
          value={node.stage ?? ''}
          disabled={pending}
          onChange={(e) =>
            onOp({ op: 'set_stage', job, stage: e.target.value })
          }
        >
          <option value="">{t('designer.noStage')}</option>
          {stages.map((s) => (
            <option key={s} value={s}>
              {s}
            </option>
          ))}
        </NativeSelect>
      ) : null}

      <div className="flex flex-wrap items-center gap-1.5">
        <span className="text-xs font-semibold">
          {t('definitionGraph.needs')}
        </span>
        {node.needs.map((need) => (
          <button
            key={need}
            type="button"
            disabled={pending}
            aria-label={t('designer.removeNeed', { name: need })}
            onClick={() => onOp({ op: 'remove_need', job, need })}
            className="flex items-center gap-1 rounded-full border border-border bg-muted/40 px-2 py-0.5 text-xs hover:bg-muted focus-visible:ring-2 focus-visible:ring-ring focus-visible:outline-none"
          >
            {need}
            <XGlassIcon size="1em" aria-hidden="true" />
          </button>
        ))}
        {others.length > 0 ? (
          <NativeSelect
            aria-label={t('designer.addNeed')}
            value=""
            disabled={pending}
            onChange={(e) =>
              onOp({ op: 'add_need', job, need: e.target.value })
            }
          >
            <option value="" disabled>
              {t('designer.addNeed')}
            </option>
            {others.map((j) => (
              <option key={j} value={j}>
                {j}
              </option>
            ))}
          </NativeSelect>
        ) : null}
      </div>

      <ol aria-label={t('definitionGraph.steps')} className="space-y-1">
        {steps.map((step, i) => (
          <li key={`${i}-${step}`} className="flex items-center gap-1">
            <TruncatedText
              as="span"
              text={`${i + 1}. ${step}`}
              className="min-w-0 flex-1 truncate font-mono text-xs"
            />
            <Button
              size="sm"
              variant="ghost"
              className={ICON_BUTTON}
              disabled={pending || i === 0}
              aria-label={t('designer.moveUp', { number: i + 1 })}
              onClick={() =>
                onOp({ op: 'move_step', job, index: i, dest: i - 1 })
              }
            >
              <ArrowUpGlassIcon size="1.2em" aria-hidden="true" />
            </Button>
            <Button
              size="sm"
              variant="ghost"
              className={ICON_BUTTON}
              disabled={pending || i === steps.length - 1}
              aria-label={t('designer.moveDown', { number: i + 1 })}
              onClick={() =>
                onOp({ op: 'move_step', job, index: i, dest: i + 1 })
              }
            >
              <ArrowDownGlassIcon size="1.2em" aria-hidden="true" />
            </Button>
            <Button
              size="sm"
              variant="ghost"
              className={ICON_BUTTON}
              disabled={pending || steps.length === 1}
              aria-label={t('designer.removeStep', { number: i + 1 })}
              onClick={() => onOp({ op: 'remove_step', job, index: i })}
            >
              <TrashGlassIcon size="1.2em" aria-hidden="true" />
            </Button>
          </li>
        ))}
      </ol>

      <form
        className="flex flex-wrap items-center gap-1.5"
        onSubmit={(e) => {
          e.preventDefault()
          if (kind === 'notify') {
            if (!incomplete) {
              onOp({
                op: 'add_step',
                job,
                uses: kind,
                with: { channel, message: message.trim(), on: when },
              })
              setMessage('')
            }
          } else if (kind === 'release') {
            const args = {
              ...(tag.trim() ? { tag: tag.trim() } : {}),
              ...(prerelease ? { prerelease: 'true' } : {}),
            }
            onOp({ op: 'add_step', job, uses: kind, with: args })
            setTag('')
          } else if (kind !== 'run') {
            onOp({ op: 'add_step', job, uses: kind })
          } else if (command.trim()) {
            onOp({ op: 'add_step', job, run: command })
            setCommand('')
          }
        }}
      >
        <NativeSelect
          aria-label={t('designer.stepKind')}
          value={kind}
          onChange={(e) =>
            setKind(kinds.find((k) => k === e.target.value) ?? 'run')
          }
        >
          {kinds.map((k) => (
            <option key={k} value={k}>
              {k}
            </option>
          ))}
        </NativeSelect>
        {kind === 'run' ? (
          <Input
            aria-label={t('designer.command')}
            placeholder={t('designer.command')}
            value={command}
            onChange={(e) => setCommand(e.target.value)}
            className="min-w-0 flex-1"
          />
        ) : null}
        {kind === 'release' ? (
          <>
            <Input
              aria-label={t('designer.releaseTag')}
              placeholder={t('designer.releaseTag')}
              value={tag}
              onChange={(e) => setTag(e.target.value)}
              className="min-w-0 flex-1"
            />
            <label className="flex items-center gap-1.5 text-xs text-muted-foreground">
              <Checkbox
                checked={prerelease}
                onCheckedChange={(v) => setPrerelease(v === true)}
              />
              {t('designer.prerelease')}
            </label>
            <p className="w-full text-xs text-muted-foreground">
              {t('designer.releaseHint')}
            </p>
          </>
        ) : null}
        {kind === 'notify' ? (
          <>
            <NativeSelect
              aria-label={t('designer.channel')}
              value={channel}
              onChange={(e) => setChannel(e.target.value)}
            >
              <option value="" disabled>
                {t('designer.channel')}
              </option>
              {notifyChannels?.map((c) => (
                <option key={c.value} value={c.value}>
                  {c.label}
                </option>
              ))}
            </NativeSelect>
            <NativeSelect
              aria-label={t('designer.notifyWhen')}
              value={when}
              onChange={(e) =>
                setWhen(
                  NOTIFY_WHEN.find((w) => w === e.target.value) ?? 'failure',
                )
              }
            >
              <option value="failure">{t('designer.notifyFailure')}</option>
              <option value="always">{t('designer.notifyAlways')}</option>
            </NativeSelect>
            <Input
              aria-label={t('designer.message')}
              placeholder={t('designer.message')}
              value={message}
              onChange={(e) => setMessage(e.target.value)}
              className="min-w-0 flex-1"
            />
            <p className="w-full text-xs text-muted-foreground">
              {t('designer.channelHint')}
            </p>
          </>
        ) : null}
        <Button
          type="submit"
          size="sm"
          variant="outline"
          disabled={pending || incomplete}
        >
          {t('designer.addStep')}
        </Button>
      </form>

      <Button
        size="sm"
        variant="ghost"
        className="self-start text-destructive"
        disabled={pending}
        onClick={onRemove}
      >
        <TrashGlassIcon size="1.4em" aria-hidden="true" />
        {t('designer.removeJob')}
      </Button>
    </div>
  )
}

// ref: 602215ae4219

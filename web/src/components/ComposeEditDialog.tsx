import { isHeld } from '../lib/heldAction'
import { PendingApprovalNotice } from './PendingApprovalNotice'
import { useDeferredValue, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PencilGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { useEditCompose } from '../queries/composeEdit'
import { useComposePreview, useComposeRevision } from '../queries/composeStack'
import { lineDiff } from '../lib/lineDiff'
import { ComposeLockNotice } from './ComposeLockNotice'
import { ComposeCheckReport } from './ComposeCheckReport'
import { UndeclaredNetworkFix } from './UndeclaredNetworkFix'
import type { PortChoice } from '../types/composeChoices'
import {
  PolicyOverrideNotice,
  type PolicyOverrideActions,
} from './deploy/PolicyOverrideNotice'
import { ApiError } from '../lib/apiError'
import type { ComposeRevision, ComposeStackService } from '../types/compose'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Textarea } from '@/components/ui/textarea'
import { toast } from '@/components/ui/toast'

function EditForm({
  appId,
  base,
  services,
  onDone,
}: {
  appId: string
  base: ComposeRevision & { compose: string }
  services: ComposeStackService[]
  onDone: () => void
}) {
  const { t } = useTranslation('compose')
  // Frozen at open, so a refetch cannot move the base under a half-typed edit.
  const [start] = useState(base)
  const [text, setText] = useState(start.compose)
  const [reviewed, setReviewed] = useState<string | null>(null)
  const checked = useDeferredValue(reviewed)
  const [choices, setChoices] = useState<PortChoice[]>([])
  const preview = useComposePreview(
    checked ?? '',
    start.profiles ?? [],
    appId,
    choices,
  )
  const save = useEditCompose(appId)
  // Kept across a refused override, whose error is no longer the violation.
  const [policyBlock, setPolicyBlock] =
    useState<PolicyOverrideActions['policyBlock']>(null)
  const changed = text.trim() !== start.compose.trim()
  const empty = text.trim() === ''
  const reviewing = reviewed === text
  const lines = reviewing ? lineDiff(start.compose, text) : null
  const problems = preview.error
    ? [preview.error.message]
    : (preview.data?.errors ?? [])

  function deploy(reason?: string) {
    const override =
      reason && policyBlock
        ? {
            reason,
            codes: [
              ...new Set(
                policyBlock.violations.map((v) =>
                  v.service ? `${v.service}:${v.code}` : v.code,
                ),
              ),
            ],
          }
        : undefined
    save.mutate(
      {
        compose: text,
        baseRevision: start.revision,
        profiles: start.profiles,
        override,
        choices,
      },
      {
        onSuccess: () => {
          toast.add({ title: t('edit.done'), type: 'success' })
          onDone()
        },
        onError: (error) => {
          if (error instanceof ApiError && error.code === 'policy_violation') {
            setPolicyBlock({
              message: error.message,
              violations: error.violations ?? [],
            })
          }
        },
      },
    )
  }

  return (
    <div className="grid min-w-0 gap-3">
      <Textarea
        aria-label={t('edit.fileLabel')}
        aria-invalid={empty || (reviewing && problems.length > 0)}
        spellCheck={false}
        className="max-h-[50dvh] min-h-64 font-mono text-xs md:text-xs"
        value={text}
        onChange={(e) => {
          setText(e.target.value)
          // A block belongs to the file that was sent.
          setPolicyBlock(null)
          if (save.isError) save.reset()
        }}
      />
      {empty ? (
        <p role="alert" className="text-sm text-destructive">
          {t('edit.empty')}
        </p>
      ) : null}
      {reviewing && lines ? (
        <pre
          aria-label={t('edit.changes')}
          className="max-h-48 overflow-auto rounded-md border border-border bg-muted/30 p-2 font-mono text-xs"
        >
          {lines.map((line, i) => (
            <div
              // Lines repeat and the list never reorders.
              key={i}
              className={
                line.type === 'added' ? 'text-tone-success' : 'text-tone-danger'
              }
            >
              {line.type === 'added' ? '+ ' : '- '}
              {line.text}
            </div>
          ))}
        </pre>
      ) : null}
      {reviewing && problems.length > 0 ? (
        <ul role="alert" className="grid gap-1 text-sm text-destructive">
          {problems.map((problem) => (
            <li key={problem}>{problem}</li>
          ))}
        </ul>
      ) : null}
      {reviewing ? (
        <UndeclaredNetworkFix
          messages={[
            ...problems,
            ...(preview.data?.notices ?? []).map((n) => n.message),
          ]}
          yaml={text}
          onChange={(next) => {
            setText(next)
            setPolicyBlock(null)
            if (save.isError) save.reset()
          }}
        />
      ) : null}
      {reviewing && preview.data ? (
        <ComposeCheckReport
          data={preview.data}
          choices={choices}
          onChoicesChange={(next) => {
            setChoices(next)
            setPolicyBlock(null)
            if (save.isError) save.reset()
          }}
        />
      ) : null}
      <ComposeLockNotice services={services} />
      {isHeld(save.error) ? (
        <PendingApprovalNotice />
      ) : save.isError && !policyBlock ? (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>{save.error.message}</AlertDescription>
        </Alert>
      ) : null}
      {reviewing && policyBlock && !isHeld(save.error) ? (
        <PolicyOverrideNotice
          actions={{
            appName:
              policyBlock.violations.find((v) => v.service)?.service ?? appId,
            policyBlock,
            overridePolicy: deploy,
            imagePending: save.isPending,
            imageError: save.error,
          }}
        />
      ) : null}
      <ModalFooter status={changed ? undefined : t('edit.unchanged')}>
        {reviewing ? (
          <Button
            type="button"
            disabled={
              save.isPending ||
              preview.isFetching ||
              preview.data?.verdict === 'blocked'
            }
            onClick={() => {
              deploy()
            }}
          >
            {t('edit.deploy')}
          </Button>
        ) : (
          <Button
            type="button"
            disabled={!changed || empty}
            onClick={() => {
              setReviewed(text)
            }}
          >
            {t('edit.review')}
          </Button>
        )}
      </ModalFooter>
    </div>
  )
}

export function ComposeEditDialog({
  appId,
  currentRevision,
  services,
}: {
  appId: string
  currentRevision?: number
  services: ComposeStackService[]
}) {
  const { t } = useTranslation('compose')
  const [open, setOpen] = useState(false)
  const revision = useComposeRevision(appId, open ? currentRevision : undefined)
  if (currentRevision === undefined) return null
  const compose = revision.data?.compose

  return (
    <>
      <Button
        type="button"
        size="sm"
        variant="outline"
        disabled={services.some((s) => s.protected)}
        onClick={() => {
          setOpen(true)
        }}
      >
        <PencilGlassIcon size="1.4em" />
        {t('edit.button')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="lg"
        keepOpenOnOutsidePress
        title={t('edit.title')}
        subtitle={t('edit.description')}
        focusBody
      >
        {revision.isError ? (
          <p role="alert" className="text-sm text-destructive">
            {revision.error.message}
          </p>
        ) : revision.data && compose !== undefined ? (
          <EditForm
            appId={appId}
            base={{ ...revision.data, compose }}
            services={services}
            onDone={() => {
              setOpen(false)
            }}
          />
        ) : (
          <p role="status" className="text-sm text-muted-foreground">
            {t('rollbackDiff.loading')}
          </p>
        )}
      </ModalShell>
    </>
  )
}

// ref: cd9f43cd6a6b

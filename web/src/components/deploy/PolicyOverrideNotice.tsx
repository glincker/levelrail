import { lazy, Suspense, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Button } from '@/components/ui/button'
import { ModalShell } from '@/components/ui/modal-shell'
import { Textarea } from '@/components/ui/textarea'
import type { ApiPolicyViolation } from '../../lib/apiError'

const RehearseNow = lazy(() =>
  import('./RehearseNow').then((m) => ({ default: m.RehearseNow })),
)

const LicenseBlockFix = lazy(() =>
  import('../policy/LicenseBlockFix').then((m) => ({
    default: m.LicenseBlockFix,
  })),
)

export interface PolicyOverrideActions {
  appName: string
  policyBlock: { message: string; violations: ApiPolicyViolation[] } | null
  overridePolicy: (reason: string) => void
  imagePending: boolean
  imageError: Error | null
}

/** Every rule the override would waive, not only the first. */
function ViolationList({ violations }: { violations: ApiPolicyViolation[] }) {
  return (
    <ul className="list-disc space-y-1 ps-4 text-xs text-muted-foreground">
      {violations.map((v, i) => (
        // One rule can report the same code twice and the list never reorders.
        <li key={i}>
          {v.service ? `${v.service}: ` : null}
          {v.message}. {v.next_action}
        </li>
      ))}
    </ul>
  )
}

/** Shown only after the server refused a deploy with the policy code. */
export function PolicyOverrideNotice({
  actions,
}: {
  actions: PolicyOverrideActions
}) {
  const { t } = useTranslation('smartDeploy')
  const [open, setOpen] = useState(false)
  const [reason, setReason] = useState('')
  if (!actions.policyBlock) return null
  const { violations } = actions.policyBlock
  // A refused override (for example not root) replaces the policy message.
  const refused =
    actions.imageError &&
    actions.imageError.message !== actions.policyBlock.message
      ? actions.imageError.message
      : null
  return (
    <div
      role="alert"
      className="space-y-2 rounded-lg border border-destructive p-3"
    >
      <p className="text-sm font-medium text-destructive">
        {t('policyOverride.blocked')}
      </p>
      {violations.length > 0 ? (
        <ViolationList violations={violations} />
      ) : (
        <p className="text-xs text-muted-foreground">
          {actions.policyBlock.message}
        </p>
      )}
      {violations.some((v) => v.code === 'policy_rehearsal_required') ? (
        <Suspense fallback={null}>
          <RehearseNow appName={actions.appName} />
        </Suspense>
      ) : null}
      {violations.some((v) => v.code.startsWith('policy_license_')) ? (
        <Suspense fallback={null}>
          <LicenseBlockFix appName={actions.appName} />
        </Suspense>
      ) : null}
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setOpen(true)
        }}
      >
        {t('policyOverride.offer')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={setOpen}
        size="sm"
        title={t('policyOverride.title')}
        footer={
          <>
            <Button
              type="button"
              variant="outline"
              onClick={() => {
                setOpen(false)
              }}
            >
              {t('policyOverride.cancel')}
            </Button>
            <Button
              type="button"
              variant="destructive"
              disabled={!reason.trim() || actions.imagePending}
              onClick={() => {
                actions.overridePolicy(reason.trim())
              }}
            >
              {t('policyOverride.confirm')}
            </Button>
          </>
        }
      >
        <div className="space-y-2">
          <ViolationList violations={violations} />
          <label htmlFor="policy-reason" className="text-sm font-medium">
            {t('policyOverride.reason')}
          </label>
          <Textarea
            id="policy-reason"
            value={reason}
            onChange={(e) => {
              setReason(e.target.value)
            }}
          />
          <p className="text-xs text-muted-foreground">
            {t('policyOverride.hint')}
          </p>
          {refused ? (
            <p className="text-xs text-destructive">{refused}</p>
          ) : null}
        </div>
      </ModalShell>
    </div>
  )
}

// ref: b686b40cd0d1

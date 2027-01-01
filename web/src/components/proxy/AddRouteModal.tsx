// Add a route in one place: address with a live DNS check, destination, then the
// server's own check of that destination before anything is saved.
import { useId, useMemo, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Link } from '@tanstack/react-router'
import { ApiErrorAlert } from '@/components/ApiErrorAlert'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { CopyButton } from '@/components/ui/copy-button'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { ModalShell } from '@/components/ui/modal-shell'
import { LiveDnsHint } from '@/components/domains/LiveDnsHint'
import { StandaloneTargetPicker } from '@/components/domains/StandaloneTargetPicker'
import { useDebouncedValue } from '../../hooks/useDebouncedValue'
import {
  DEFAULT_ADVANCED,
  EMPTY_TARGET,
  STANDALONE_SCOPE,
  buildStandaloneInput,
  targetString,
  type TargetDraft,
} from '../../lib/standaloneDomain'
import {
  StandaloneConfirmationError,
  useCreateStandaloneDomain,
  useValidateStandalone,
  type StandaloneDomain,
  type StandaloneDomainInput,
} from '../../queries/standaloneDomains'
import { addRouteCommand } from './routeCommands'
import { StepTrail } from './StepTrail'

const VALIDATE_DELAY_MS = 400
const STEPS = ['address', 'destination', 'check'] as const

export default function AddRouteModal({ onClose }: { onClose: () => void }) {
  const { t } = useTranslation('proxyPage')
  const [step, setStep] = useState(0)
  const [domain, setDomain] = useState('')
  const [draft, setDraft] = useState<TargetDraft>(EMPTY_TARGET)
  const [confirmedFor, setConfirmedFor] = useState('')
  const [lateReasons, setLateReasons] = useState<string[]>([])
  const [saved, setSaved] = useState<StandaloneDomain | null>(null)
  const create = useCreateStandaloneDomain()
  const confirmId = useId()

  const input = buildStandaloneInput(domain, draft, DEFAULT_ADVANCED)
  const key = JSON.stringify(input)
  const debouncedKey = useDebouncedValue(key, VALIDATE_DELAY_MS)
  const debounced = useMemo(
    () => JSON.parse(debouncedKey) as StandaloneDomainInput,
    [debouncedKey],
  )
  const validation = useValidateStandalone(
    debounced,
    Boolean(debounced.domain || debounced.target),
  )
  // Only a check of exactly what is on screen counts.
  const result = debouncedKey === key ? validation.data : undefined
  const target = targetString(draft)
  const reasons = result?.assessment.needs_confirmation?.length
    ? result.assessment.needs_confirmation
    : lateReasons
  const confirmed = confirmedFor === key
  const domainError = domain.trim() ? result?.domain_error : undefined
  const passed = Boolean(result && !result.domain_error && !result.target_error)
  const command = addRouteCommand(
    input.domain ?? '',
    target,
    reasons.length > 0,
  )
  const canSave =
    passed && (reasons.length === 0 || confirmed) && !create.isPending

  // Wait for the check of what is typed, so a bad value is named on its own step.
  const checked =
    debouncedKey === key && (validation.isError || Boolean(result))
  const canNext =
    step === 0
      ? Boolean(domain.trim()) && checked && !domainError
      : Boolean(target) && checked && !result?.target_error

  const save = () => {
    create.mutate(
      { ...input, confirm: confirmed },
      {
        onSuccess: setSaved,
        onError: (e) => {
          if (e instanceof StandaloneConfirmationError) {
            setLateReasons(e.reasons)
            setConfirmedFor('')
          }
        },
      },
    )
  }

  return (
    <ModalShell
      open
      onOpenChange={(open) => {
        if (!open) onClose()
      }}
      size="lg"
      title={t('add.title')}
      subtitle={t('add.subtitle')}
      footer={
        saved ? (
          <Button onClick={onClose}>{t('close')}</Button>
        ) : (
          <>
            <Button
              variant="outline"
              onClick={() => (step === 0 ? onClose() : setStep(step - 1))}
            >
              {t(step === 0 ? 'cancel' : 'add.back')}
            </Button>
            {step < 2 ? (
              <Button disabled={!canNext} onClick={() => setStep(step + 1)}>
                {t('add.next')}
              </Button>
            ) : (
              <Button disabled={!canSave} onClick={save}>
                {t('add.save')}
              </Button>
            )}
          </>
        )
      }
    >
      {saved ? (
        <div className="space-y-3 text-sm" aria-live="polite">
          <p className="font-medium">
            {t('add.saved', { domain: saved.domain })}
          </p>
          <Button
            variant="outline"
            render={
              <Link
                to="/domains/$domain"
                params={{ domain: saved.domain }}
                search={{ app: STANDALONE_SCOPE }}
              />
            }
          >
            {t('add.openDomain')}
          </Button>
        </div>
      ) : (
        <div className="space-y-4">
          <StepTrail
            label={t('inFront.progress')}
            steps={STEPS.map((id) => t(`add.step.${id}`))}
            current={step}
          />
          {step === 0 ? (
            <>
              <Field>
                <FieldLabel htmlFor="add-route-domain">
                  {t('add.domain')}
                </FieldLabel>
                <Input
                  id="add-route-domain"
                  className="font-mono"
                  placeholder="app.example.com"
                  autoComplete="off"
                  value={domain}
                  onChange={(e) => setDomain(e.target.value)}
                  aria-invalid={domainError ? true : undefined}
                />
                {domainError ? <FieldError>{domainError}</FieldError> : null}
              </Field>
              <p className="text-sm text-muted-foreground">{t('add.dns')}</p>
              <LiveDnsHint domains={domain.trim() ? [domain.trim()] : []} />
            </>
          ) : null}
          {step === 1 ? (
            <>
              <StandaloneTargetPicker draft={draft} onChange={setDraft} />
              <div aria-live="polite" className="text-sm">
                {target && result?.target_error ? (
                  <p className="text-destructive">{result.target_error}</p>
                ) : target && !result && !validation.isError ? (
                  <p className="text-muted-foreground">{t('add.checking')}</p>
                ) : null}
              </div>
            </>
          ) : null}
          {step === 2 ? (
            <div className="space-y-3 text-sm">
              <div aria-live="polite" className="rounded-lg bg-muted p-3">
                {validation.isError ? (
                  <span className="text-destructive">
                    {t('add.checkFailed')}
                  </span>
                ) : !result ? (
                  t('add.checking')
                ) : passed ? (
                  <span className="font-mono break-all">
                    {t('add.checked', {
                      domain: input.domain,
                      url: result.target_url ?? target,
                    })}
                  </span>
                ) : (
                  <span className="text-destructive">
                    {result.domain_error || result.target_error}
                  </span>
                )}
              </div>
              <p className="text-muted-foreground">{t('add.https')}</p>
              <p className="text-muted-foreground">{t('add.noTest')}</p>
              {reasons.length > 0 ? (
                <div className="flex items-start gap-2 rounded-lg bg-amber-500/10 p-3">
                  <Checkbox
                    id={confirmId}
                    checked={confirmed}
                    onCheckedChange={(on) =>
                      setConfirmedFor(on === true ? key : '')
                    }
                  />
                  <label htmlFor={confirmId}>
                    {t('add.confirm')} {reasons.join(' ')}
                  </label>
                </div>
              ) : null}
              <div className="flex items-center gap-2 rounded-lg bg-muted py-1 pr-1 pl-3">
                <code className="min-w-0 flex-1 font-mono text-xs break-all">
                  {command}
                </code>
                <CopyButton value={command} />
              </div>
              {create.error &&
              !(create.error instanceof StandaloneConfirmationError) ? (
                <ApiErrorAlert error={create.error} />
              ) : null}
            </div>
          ) : null}
        </div>
      )}
    </ModalShell>
  )
}

// ref: dec2130c0889

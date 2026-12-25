import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon, TriangleAlertGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { InfoTip } from '@/components/ui/info-tip'
import { Input } from '@/components/ui/input'
import { RemovableChip } from '@/components/ui/removable-chip'
import { addressCovered, parseNetwork, PRIVATE_NETWORKS } from './network'

/** Allowed networks as chips, with the caller's own address and private ranges one tap away. */
export function NetworkPicker({
  value,
  onChange,
  address,
}: {
  value: string[]
  onChange: (value: string[]) => void
  /** The address the server sees for the caller. */
  address: string
}) {
  const { t } = useTranslation('sso')
  const id = useId()
  const [text, setText] = useState('')
  const typed = text.trim()
  const invalid = typed !== '' && parseNetwork(typed) === null
  const duplicate = value.includes(typed)
  const covered = addressCovered(address, value)
  const label = t('policy.allowlist')
  const add = (network: string) => onChange([...value, network])
  const presets = PRIVATE_NETWORKS.filter((n) => !value.includes(n))
  const canAddOwn =
    parseNetwork(address) !== null &&
    (value.length === 0 || !covered) &&
    !value.includes(address)

  function addTyped() {
    if (typed === '' || invalid) return
    if (!duplicate) add(typed)
    setText('')
  }

  return (
    <div className="space-y-2">
      <p className="flex items-center gap-1 text-sm font-medium">
        <label htmlFor={id}>{label}</label>
        <InfoTip label={t('policy.form.about', { name: label })}>
          {t('policy.form.networksInfo')}
        </InfoTip>
      </p>
      <div className="flex flex-wrap items-center gap-1.5">
        {value.length === 0 ? (
          <span className="text-sm text-muted-foreground">
            {t('policy.form.anyNetwork')}
          </span>
        ) : (
          value.map((network) => (
            <RemovableChip
              key={network}
              label={network}
              onRemove={() => onChange(value.filter((n) => n !== network))}
            />
          ))
        )}
      </div>
      <div className="flex flex-wrap items-center gap-1.5">
        {canAddOwn ? (
          <Button
            type="button"
            size="sm"
            variant="secondary"
            onClick={() => add(address)}
          >
            <PlusGlassIcon aria-hidden="true" />
            {t('policy.form.addMine', { address })}
          </Button>
        ) : null}
        {presets.map((network) => (
          <Button
            key={network}
            type="button"
            size="sm"
            variant="ghost"
            className="tabular-nums"
            aria-label={t('policy.form.addPrivate', { network })}
            onClick={() => add(network)}
          >
            <PlusGlassIcon aria-hidden="true" />
            {network}
          </Button>
        ))}
      </div>
      <div className="flex items-center gap-2">
        <Input
          id={id}
          className="max-w-72 font-mono"
          placeholder="203.0.113.0/24"
          autoComplete="off"
          spellCheck={false}
          value={text}
          aria-invalid={invalid || undefined}
          aria-describedby={invalid ? `${id}-error` : undefined}
          onChange={(e) => setText(e.target.value)}
          onKeyDown={(e) => {
            if (e.key !== 'Enter') return
            // Enter adds the network; it must not submit a half-written policy.
            e.preventDefault()
            addTyped()
          }}
        />
        <Button
          type="button"
          variant="outline"
          disabled={typed === '' || invalid}
          onClick={addTyped}
        >
          {t('policy.form.add')}
        </Button>
      </div>
      {invalid ? (
        <p id={`${id}-error`} role="alert" className="text-xs text-tone-danger">
          {t('policy.form.networkInvalid')}
        </p>
      ) : null}
      {covered ? null : (
        <Alert variant="destructive">
          <TriangleAlertGlassIcon className="text-tone-warning" size="1.7em" />
          <AlertDescription>
            {t('policy.form.lockout', { address })}
          </AlertDescription>
        </Alert>
      )}
    </div>
  )
}

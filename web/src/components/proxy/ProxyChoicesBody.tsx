import { useId, useState } from 'react'
import { useTranslation } from 'react-i18next'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import { CodeBlock, CommandBlock } from '@/components/ui/code-block'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import {
  useProxyChoices,
  type ProxyChoice,
  type ProxyChoiceKind,
  type ProxyChoiceSwitch,
} from '../../queries/proxyOptions'

function ChoiceTile({
  option,
  name,
  checked,
  onPick,
}: {
  option: ProxyChoice
  name: string
  checked: boolean
  onPick: () => void
}) {
  const { t } = useTranslation('ipAccess')
  return (
    <label className="flex cursor-pointer flex-col gap-1.5 rounded-lg border border-border px-3 py-2 hover:bg-muted/40 has-checked:border-ring has-checked:bg-muted/40 has-focus-visible:ring-2 has-focus-visible:ring-ring">
      <input
        type="radio"
        name={name}
        className="sr-only"
        checked={checked}
        onChange={onPick}
      />
      <span className="text-sm font-medium text-foreground">
        {option.title}
      </span>
      <span className="flex flex-wrap gap-1">
        {option.recommended ? (
          <Badge variant="info">{t('proxyChoices.recommended')}</Badge>
        ) : null}
        {option.selected ? (
          <Badge variant="success">{t('proxyChoices.inUse')}</Badge>
        ) : null}
        {option.detected ? (
          <Badge variant="muted">{t('proxyChoices.detected')}</Badge>
        ) : null}
        {option.restart_required ? (
          <Badge variant="warning">{t('proxyChoices.restart')}</Badge>
        ) : null}
      </span>
    </label>
  )
}

function SwitchSteps({ steps }: { steps: ProxyChoiceSwitch }) {
  const { t } = useTranslation('ipAccess')
  const plan = steps.plan
  return (
    <div className="min-w-0 space-y-3">
      <h3 className="flex flex-wrap items-center gap-2 text-sm font-medium text-foreground">
        {t('proxyChoices.steps')}
        {steps.restart_required ? (
          <Badge variant="warning">{t('proxyChoices.restart')}</Badge>
        ) : null}
      </h3>
      {steps.commands.length > 0 ? (
        <ol className="space-y-2">
          {steps.commands.map((c) => (
            <li key={c.run} className="min-w-0 space-y-1">
              <p className="text-xs text-muted-foreground">{c.why}</p>
              <CommandBlock code={c.run} label={c.why} wrap />
            </li>
          ))}
        </ol>
      ) : null}
      {steps.notes.length > 0 ? (
        <ul className="list-disc space-y-1 pl-5 text-xs text-muted-foreground">
          {steps.notes.map((note) => (
            <li key={note}>{note}</li>
          ))}
        </ul>
      ) : null}
      {plan ? (
        <div className="min-w-0 space-y-2">
          {plan.needs_rebind && plan.rebind ? (
            <CommandBlock
              code={plan.rebind}
              label={t('proxyChoices.rebind')}
              wrap
            />
          ) : null}
          <CodeBlock
            code={plan.snippet}
            title={plan.snippet_path || undefined}
            label={t('proxyChoices.snippet', { domain: plan.domain })}
          />
          <ol className="list-decimal space-y-1 pl-5 text-xs text-muted-foreground">
            {plan.steps.map((step) => (
              <li key={step}>{step}</li>
            ))}
          </ol>
        </div>
      ) : null}
    </div>
  )
}

export default function ProxyChoicesBody() {
  const { t } = useTranslation('ipAccess')
  const name = useId()
  const domainId = useId()
  const [use, setUse] = useState<ProxyChoiceKind>('builtin')
  const [draft, setDraft] = useState('')
  const [domain, setDomain] = useState('')
  const { data, error } = useProxyChoices(use, domain)
  const chosen = data?.options.find((o) => o.kind === use)
  const steps = data?.switch?.use === use ? data.switch : undefined

  return (
    <div className="min-w-0 space-y-4 pt-3">
      {error ? (
        <p role="alert" className="text-sm text-destructive">
          {t('proxyChoices.failed', { message: error.message })}
        </p>
      ) : null}
      <form
        className="flex flex-wrap items-center gap-2"
        onSubmit={(e) => {
          e.preventDefault()
          setDomain(draft.trim())
        }}
      >
        <Label htmlFor={domainId}>{t('proxyChoices.domain')}</Label>
        <Input
          id={domainId}
          className="w-64 max-w-full"
          value={draft}
          placeholder={t('proxyChoices.domainPlaceholder')}
          onChange={(e) => {
            setDraft(e.target.value)
          }}
        />
        <Button type="submit" size="sm" variant="outline">
          {t('proxyChoices.show')}
        </Button>
      </form>
      {error && !data ? (
        <Button
          type="button"
          size="sm"
          variant="ghost"
          onClick={() => {
            setDraft('')
            setDomain('')
            setUse('builtin')
          }}
        >
          {t('proxyChoices.reset')}
        </Button>
      ) : null}
      {data ? (
        <>
          {data.holders.map((h) => (
            <p
              key={`${h.port}-${h.container}`}
              className="text-xs text-muted-foreground"
            >
              {t('proxyChoices.holder', {
                port: h.port,
                container: h.container,
                image: h.image,
              })}
            </p>
          ))}
          <fieldset>
            <legend className="sr-only">{t('proxyChoices.legend')}</legend>
            <div className="grid gap-2 sm:grid-cols-2 lg:grid-cols-4">
              {data.options.map((o) => (
                <ChoiceTile
                  key={o.kind}
                  option={o}
                  name={name}
                  checked={use === o.kind}
                  onPick={() => {
                    setUse(o.kind)
                  }}
                />
              ))}
            </div>
          </fieldset>
          {chosen ? (
            <dl className="grid gap-3 text-sm md:grid-cols-2">
              <div>
                <dt className="font-medium text-foreground">
                  {t('proxyChoices.https')}
                </dt>
                <dd className="text-muted-foreground">{chosen.https}</dd>
              </div>
              <div>
                <dt className="font-medium text-foreground">
                  {t('proxyChoices.deploys')}
                </dt>
                <dd className="text-muted-foreground">{chosen.deploys}</dd>
              </div>
            </dl>
          ) : null}
          {steps ? <SwitchSteps steps={steps} /> : null}
        </>
      ) : null}
    </div>
  )
}

// ref: d130d2817b84

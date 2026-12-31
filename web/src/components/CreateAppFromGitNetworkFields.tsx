import type { ReactNode } from 'react'
import { useTranslation } from 'react-i18next'
import type {
  FieldErrors,
  UseFormRegister,
  UseFormSetValue,
} from 'react-hook-form'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldHint,
  FieldLabel,
  FieldSectionLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Switch } from '@/components/ui/switch'
import { usePersistedFlag } from '../hooks/usePersistedFlag'
import { HEALTH_CHECK_DEFAULT_PATH } from '../lib/healthCheckDefaults'
import { BrandIcon, type BrandIconName } from './BrandIcon'
import { LiveDnsHint } from './domains/LiveDnsHint'
import { normalizeDomainInput } from '../lib/domainWizard'
import type { FormInput } from '../lib/createAppFromGit'

// First word of a framework default or preset name, to its brand mark.
const FRAMEWORK_MARKS: Partial<Record<string, BrandIconName>> = {
  next: 'nextjs',
  'next.js': 'nextjs',
  nuxt: 'nuxt',
  astro: 'astro',
  vite: 'vite',
  sveltekit: 'svelte',
}

// Turns the detect API's port_source into a translated line and its mark.
function PortOrigin({ source }: { source: string }) {
  const { t } = useTranslation('gitSource')
  const script = /^from scripts\.(\w+) flag$/.exec(source)?.[1]
  const framework = /^from (.+) (?:default|preset)$/.exec(source)?.[1]
  let mark: BrandIconName | undefined
  let text = t('network.portFrom.repo')
  if (source === 'from Dockerfile EXPOSE') {
    mark = 'docker'
    text = t('network.portFrom.dockerfile')
  } else if (script) {
    mark = 'node'
    text = t('network.portFrom.script', { name: script })
  } else if (framework) {
    mark = FRAMEWORK_MARKS[framework.split(' ')[0]?.toLowerCase() ?? '']
    text = t('network.portFrom.framework', { name: framework })
  }
  return (
    <FieldDescription className="flex items-center gap-1.5">
      {mark ? <BrandIcon name={mark} className="size-4 shrink-0" /> : null}
      {text}
    </FieldDescription>
  )
}

// Port, domain and health check sections of the create-from-git form.
export function CreateAppFromGitNetworkFields({
  register,
  formState,
  setValue,
  domain,
  healthCheckEnabled,
  locked,
  portSource,
  onPortEdit,
  httpsOption,
}: {
  register: UseFormRegister<FormInput>
  formState: { errors: FieldErrors<FormInput> }
  setValue: UseFormSetValue<FormInput>
  domain: string
  healthCheckEnabled: boolean
  locked: boolean
  /** Where a detected port came from, null when the user owns the field. */
  portSource: string | null
  onPortEdit: () => void
  /** Rendered right under the domain field. */
  httpsOption?: ReactNode
}) {
  const { t } = useTranslation('gitSource')
  const [showMore, setShowMore] = usePersistedFlag('lr.fold.gitNetwork')
  return (
    <>
      <div className="space-y-4">
        <FieldSectionLabel>{t('network.networking')}</FieldSectionLabel>
        <Field>
          <FieldLabel htmlFor="git-app-port">{t('network.port')}</FieldLabel>
          <Input
            id="git-app-port"
            type="number"
            step="1"
            min="1"
            placeholder={t('network.portPlaceholder')}
            disabled={locked}
            {...register('port', { onChange: onPortEdit })}
          />
          <div role="status">
            {portSource === null ? (
              <FieldHint>{t('network.portHint')}</FieldHint>
            ) : (
              <PortOrigin source={portSource} />
            )}
          </div>
          <FieldError errors={[formState.errors.port]} />
        </Field>

        <Field>
          <FieldLabel htmlFor="git-app-domain">
            {t('network.domain')}
          </FieldLabel>
          <Input
            id="git-app-domain"
            className="font-mono"
            placeholder="app.example.com" // i18n-ignore
            autoComplete="off"
            spellCheck={false}
            disabled={locked}
            {...register('domain')}
          />
          <FieldError errors={[formState.errors.domain]} />
          <FieldDescription>{t('network.domainDescription')}</FieldDescription>
          {locked ? null : (
            <LiveDnsHint domains={[normalizeDomainInput(domain)]} />
          )}
        </Field>
        {httpsOption}
      </div>

      <button
        type="button"
        onClick={() => {
          setShowMore((prev) => !prev)
        }}
        aria-expanded={showMore}
        className="w-fit text-xs font-medium text-muted-foreground hover:text-foreground"
      >
        {showMore ? t('network.hideMore') : t('network.showMore')}
      </button>

      {showMore ? (
        <div className="space-y-4">
          <FieldSectionLabel>{t('network.healthCheck')}</FieldSectionLabel>
          <Field orientation="horizontal">
            <Switch
              id="git-app-health-enabled"
              checked={healthCheckEnabled}
              onCheckedChange={(checked) => {
                setValue('healthCheckEnabled', checked, {
                  shouldValidate: true,
                })
              }}
              disabled={locked}
            />
            <FieldLabel htmlFor="git-app-health-enabled">
              {t('network.healthEnable')}
            </FieldLabel>
          </Field>
          {healthCheckEnabled ? (
            <Field>
              <FieldLabel htmlFor="git-app-health-path">
                {t('network.healthPath')}
              </FieldLabel>
              <Input
                id="git-app-health-path"
                className="font-mono"
                placeholder={HEALTH_CHECK_DEFAULT_PATH}
                disabled={locked}
                {...register('healthCheckPath')}
              />
              <FieldHint>{t('network.healthHint')}</FieldHint>
              <FieldError errors={[formState.errors.healthCheckPath]} />
            </Field>
          ) : null}
        </div>
      ) : null}
    </>
  )
}

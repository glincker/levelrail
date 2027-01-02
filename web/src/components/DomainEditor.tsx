import { zodResolver } from '@hookform/resolvers/zod'
import { useFieldArray, useForm, useWatch } from 'react-hook-form'
import { z } from 'zod'
import { useEffect, useMemo, useRef, useState, type FocusEvent } from 'react'
import { Link } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { GlobeGlassIcon, PlusGlassIcon, XGlassIcon } from '@thesvg/ui-react'
import { DOMAIN_PATTERN, normalizeDomainInput } from '../lib/domainWizard'
import { DomainEnvironmentTabs } from './DomainEnvironmentTabs'
import { DomainRowTools } from './domains/DomainRowTools'
import { DomainStepper } from './domains/DomainStepper'
import { DomainMoreOptions } from './domains/DomainMoreOptions'
import { DomainSaveReport } from './domains/DomainSaveReport'
import { DomainWwwCard } from './domains/DomainWwwCard'
import type { AppDetail } from '../types/appDetail'
import { useEditAppDomains } from '../queries/appEnvironmentDomains'
import { useCertificates } from '../queries/certificates'
import { useIsStaticSite } from '../queries/staticSites'
import { useDebouncedValue } from '../hooks/useDebouncedValue'
import { AutomaticDomainRow } from './AutomaticDomainRow'
import { DomainDnsCheck } from './DomainDnsCheck'
import { useUnsavedGuard } from '../hooks/useUnsavedGuard'
import { DomainSourceChip } from './domainAttach/DomainSourceChip'
import { ProxyDomainStatus, ProxyHandledTlsBadge } from './ProxyDomainStatus'
import { certRenewalBadge } from '../lib/certStatus'
import { certTruth } from '../lib/certTruth'
import { CertTruthBadge } from './CertTruthBadge'
import { GetCertificateButton } from './GetCertificateButton'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Badge } from '@/components/ui/badge'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Field, FieldError, FieldGroup } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { toast } from '@/components/ui/toast'

// Built per render so validation messages follow the active language.
function buildDomainSchema(
  t: (key: 'editor.errors.required' | 'editor.errors.invalid') => string,
) {
  return z.object({
    domains: z.array(
      z.object({
        value: z
          .string()
          .transform(normalizeDomainInput)
          .pipe(
            z
              .string()
              .min(1, t('editor.errors.required'))
              .regex(DOMAIN_PATTERN, t('editor.errors.invalid')),
          ),
      }),
    ),
  })
}

type DomainFormValues = z.infer<ReturnType<typeof buildDomainSchema>>

function toFieldValues(domains?: string[]): { value: string }[] {
  return (domains ?? []).map((value) => ({ value }))
}

// Guided add flow: each domain row shows its DNS record status inline
// (reused DomainDnsCheck) and TLS status once saved, instead of both
// being a separate panel shown only after the fact.
export function DomainEditor({
  app,
  initialDomain,
  onInitialDomainUsed,
}: {
  app: AppDetail
  initialDomain?: string
  onInitialDomainUsed?: () => void
}) {
  useTranslation('certStatus', { useSuspense: false })
  const { t } = useTranslation('domains')
  const isStatic = useIsStaticSite(app.name)
  const [wizardOpen, setWizardOpen] = useState(false)
  const editDomains = useEditAppDomains(app.name)
  const domainSchema = useMemo(() => buildDomainSchema(t), [t])
  const { data: certificates } = useCertificates()
  const { control, register, handleSubmit, formState, setValue, reset } =
    useForm<DomainFormValues>({
      resolver: zodResolver(domainSchema),
      values: { domains: toFieldValues(app.domains) },
      // keepDirtyValues re-syncs untouched fields on save without
      // discarding edits still in progress here or in EnvEditor.
      resetOptions: { keepDirtyValues: true },
    })
  const { fields, append, remove } = useFieldArray({
    control,
    name: 'domains',
  })
  const unsavedGuard = useUnsavedGuard(formState.isDirty)
  // A ?domain= link prefills an unsaved row; saving stays a user action.
  const prefilled = useRef<string>(undefined)
  useEffect(() => {
    if (!initialDomain) {
      prefilled.current = undefined
      return
    }
    if (prefilled.current === initialDomain) return
    prefilled.current = initialDomain
    if (
      DOMAIN_PATTERN.test(initialDomain) &&
      !app.domains?.includes(initialDomain)
    ) {
      append({ value: initialDomain })
    }
    onInitialDomainUsed?.()
  }, [initialDomain, app.domains, append, onInitialDomainUsed])
  const watchedDomains = useWatch({ control, name: 'domains' }) ?? []
  const debouncedDomains = useDebouncedValue(watchedDomains, 400)
  const savedDomains = useMemo(() => new Set(app.domains ?? []), [app.domains])
  // Saving applies removals at once, so name them before the button is pressed.
  const removedDomains = (app.domains ?? []).filter(
    (d) => !watchedDomains.some((w) => w.value.trim() === d),
  )
  const certByDomain = useMemo(() => {
    const m = new Map<string, (typeof certificates)[number]>()
    for (const cert of certificates) {
      m.set(cert.domain, cert)
    }
    return m
  }, [certificates])

  const onSubmit = handleSubmit((values) => {
    // PATCH, not PUT: only this path creates DNS, watches and re-renders domain env.
    editDomains.mutate(
      { set: values.domains.map((d) => d.value) },
      {
        onSuccess: () => {
          reset(values)
          toast.add({ title: t('editor.saved'), type: 'success' })
        },
      },
    )
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <GlobeGlassIcon className="size-5" aria-hidden="true" />
          {t('editor.title')}
        </CardTitle>
        <CardDescription>
          {t('editor.descriptionBefore')}
          <Link to="/domains" className="underline">
            {t('editor.descriptionLink')}
          </Link>
          {t('editor.descriptionAfter')}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-3">
        <div className="flex justify-end">
          <Button
            type="button"
            variant="outline"
            size="sm"
            onClick={() => {
              setWizardOpen((open) => !open)
            }}
          >
            {wizardOpen ? t('wizard.close') : t('wizard.open')}
          </Button>
        </div>
        {wizardOpen ? <DomainStepper appName={app.name} /> : null}
        <DomainEnvironmentTabs appName={app.name}>
          <form
            onSubmit={(e) => {
              void onSubmit(e)
            }}
            className="space-y-3"
          >
            <AutomaticDomainRow appName={app.name} />
            {fields.length === 0 ? (
              <p className="text-sm text-muted-foreground">
                {t('editor.empty')}
              </p>
            ) : (
              <FieldGroup className="gap-3">
                {fields.map((field, index) => {
                  const domain = debouncedDomains[index]?.value?.trim() ?? ''
                  const isValidDomain = DOMAIN_PATTERN.test(domain)
                  const isSaved = savedDomains.has(domain)
                  const cert = isSaved ? certByDomain.get(domain) : undefined

                  return (
                    <div key={field.id} className="space-y-2">
                      <Field orientation="horizontal">
                        <div className="flex-1">
                          <Input
                            autoCapitalize="off"
                            autoCorrect="off"
                            spellCheck={false}
                            inputMode="url"
                            {...register(`domains.${index}.value`, {
                              onBlur: (e: FocusEvent<HTMLInputElement>) => {
                                const next = normalizeDomainInput(
                                  e.target.value,
                                )
                                if (next !== e.target.value) {
                                  setValue(`domains.${index}.value`, next, {
                                    shouldDirty: true,
                                  })
                                }
                              },
                            })}
                            className="font-mono"
                            placeholder={t('editor.inputPlaceholder')}
                            aria-label={t('editor.inputLabel')}
                          />
                          <FieldError
                            errors={
                              formState.errors.domains?.[index]?.value
                                ? [formState.errors.domains[index]?.value]
                                : undefined
                            }
                          />
                        </div>
                        <Button
                          type="button"
                          variant="ghost"
                          size="icon-sm"
                          onClick={() => {
                            remove(index)
                          }}
                        >
                          <XGlassIcon size="1.4em" aria-hidden="true" />
                          <span className="sr-only">{t('editor.remove')}</span>
                        </Button>
                      </Field>

                      {isValidDomain ? (
                        <div className="space-y-1.5 pl-1">
                          {isSaved ? (
                            <DomainSourceChip domain={domain} />
                          ) : null}
                          <DomainDnsCheck
                            appName={app.name}
                            domain={domain}
                            onUseDomain={(next) => {
                              setValue(`domains.${index}.value`, next, {
                                shouldDirty: true,
                              })
                            }}
                          />
                          {isSaved ? (
                            <>
                              <div className="flex items-center gap-2 text-xs text-muted-foreground">
                                <span>{t('editor.tlsLabel')}</span>
                                {cert ? (
                                  <>
                                    <CertTruthBadge cert={cert} />
                                    {certRenewalBadge(cert) ? (
                                      <Badge
                                        variant="destructive"
                                        title={certRenewalBadge(cert)?.hint}
                                      >
                                        {certRenewalBadge(cert)?.label}
                                      </Badge>
                                    ) : null}
                                    {certTruth(cert).wantsRealCert ? (
                                      <GetCertificateButton domain={domain} />
                                    ) : null}
                                  </>
                                ) : (
                                  <ProxyHandledTlsBadge
                                    domain={domain}
                                    fallback={
                                      <Badge variant="muted">
                                        {t('editor.provisioning')}
                                      </Badge>
                                    }
                                  />
                                )}
                              </div>
                              <ProxyDomainStatus
                                appName={app.name}
                                domain={domain}
                              />
                              <DomainWwwCard
                                appName={app.name}
                                domain={domain}
                              />
                              <DomainMoreOptions
                                appName={app.name}
                                domain={domain}
                              />
                              <DomainRowTools
                                appName={app.name}
                                domain={domain}
                                kind={isStatic ? 'static_site' : 'app'}
                              />
                            </>
                          ) : null}
                        </div>
                      ) : null}
                    </div>
                  )
                })}
              </FieldGroup>
            )}
            {removedDomains.length > 0 ? (
              <p role="alert" className="text-sm text-tone-warning">
                {t('editor.removeWarning', {
                  domains: removedDomains.join(', '),
                })}
              </p>
            ) : null}
            <div className="flex items-center gap-2 pt-1">
              <Button
                type="button"
                variant="outline"
                size="sm"
                onClick={() => {
                  append({ value: '' })
                }}
              >
                <PlusGlassIcon size="1.4em" aria-hidden="true" />
                {t('editor.add')}
              </Button>
              <Button type="submit" size="sm" disabled={editDomains.isPending}>
                {editDomains.isPending ? t('editor.saving') : t('editor.save')}
              </Button>
            </div>
            {editDomains.isError ? (
              <Alert variant="destructive">
                <AlertDescription>{editDomains.error.message}</AlertDescription>
              </Alert>
            ) : null}
            {editDomains.data ? (
              <DomainSaveReport result={editDomains.data} />
            ) : null}
          </form>
        </DomainEnvironmentTabs>
      </CardContent>
      {unsavedGuard}
    </Card>
  )
}

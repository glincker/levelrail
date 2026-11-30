import { useMemo, useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { z } from 'zod'
import { KeyGlassIcon } from '@thesvg/ui-react'
import { Dialog, DialogContent, DialogTrigger } from '@/components/ui/dialog'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Checkbox } from '@/components/ui/checkbox'
import { Switch } from '@/components/ui/switch'
import { Alert, AlertDescription } from '@/components/ui/alert'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  Field,
  FieldContent,
  FieldDescription,
  FieldError,
  FieldLabel,
  FieldTitle,
} from '@/components/ui/field'
import { AbilitiesField } from './AbilitiesField'
import { TokenCreatedView } from './TokenCreatedView'
import { InfoTip } from './kit'
import { CreateFlowShell } from './CreateFlowKit'
import { TOKEN_STEPS } from './tokenCreateSteps'
import { useCreateToken } from '../queries/tokens'
import { TOKEN_NETWORKS_MAX, parseNetworkInput } from '../lib/networkList'
import { useIsRoot } from '../hooks/useIsRoot'
import { SECRETS_REVEAL, SIGN_IN_APPROVE } from '../types/token'
import type { CreateTokenResponse, TokenAbility } from '../types/token'

// 'never' sends no_expiry (root only); the server applies 90 days when nothing is named.
const EXPIRATION_OPTIONS = [
  { value: 'never', days: undefined },
  { value: '1', days: 1 },
  { value: '7', days: 7 },
  { value: '30', days: 30 },
  { value: '90', days: 90 },
  { value: '365', days: 365 },
] as const satisfies { value: string; days: number | undefined }[]

function createTokenSchema(
  t: TFunction<'settings'>,
  tn: TFunction<'tokenNetworks'>,
) {
  return z
    .object({
      name: z.string().trim().min(1, t('tokens.create.nameRequired')),
      expiration: z.enum(['never', '1', '7', '30', '90', '365']),
      agentName: z.string().trim().max(64, t('tokens.create.agentTooLong')),
      networks: z.string().superRefine((value, ctx) => {
        const parsed = parseNetworkInput(value)
        if (parsed.invalid.length > 0) {
          ctx.addIssue({
            code: 'custom',
            message: tn('field.invalid', {
              entries: parsed.invalid.join(', '),
            }),
          })
        } else if (parsed.tooMany) {
          ctx.addIssue({
            code: 'custom',
            message: tn('field.tooMany', { max: TOKEN_NETWORKS_MAX }),
          })
        }
      }),
      abilities: z.array(
        z.enum([
          'read',
          'read:sensitive',
          'write',
          'write:sensitive',
          'deploy',
          'root',
        ]),
      ),
      allowChanges: z.boolean(),
      signInApprove: z.boolean(),
      secretsReveal: z.boolean(),
    })
    .refine((v) => v.abilities.length > 0 || v.signInApprove, {
      message: t('tokens.create.abilityRequired'),
      path: ['abilities'],
    })
    .refine((v) => !v.secretsReveal || v.abilities.includes('read:sensitive'), {
      message: t('tokens.create.secretsRevealNeedsSensitive'),
      path: ['secretsReveal'],
    })
    .refine((v) => !(v.signInApprove && v.abilities.includes('root')), {
      message: t('tokens.create.rootExclusive'),
      path: ['signInApprove'],
    })
    .refine(
      (v) =>
        !v.signInApprove ||
        SIGN_IN_APPROVE_EXPIRATIONS.some((e) => e === v.expiration),
      {
        message: t('tokens.create.signInApproveExpiry'),
        path: ['expiration'],
      },
    )
    .refine((v) => !(v.signInApprove && v.agentName.trim() !== ''), {
      message: t('tokens.create.signInApproveAgent'),
      path: ['signInApprove'],
    })
}

// The server caps signin:approve tokens at 30 days by default.
const SIGN_IN_APPROVE_EXPIRATIONS = ['1', '7', '30'] as const

type CreateTokenFormValues = z.infer<ReturnType<typeof createTokenSchema>>

export function CreateTokenDialog() {
  const { t } = useTranslation('settings')
  const { t: tn } = useTranslation('tokenNetworks')
  const [open, setOpen] = useState(false)
  const [created, setCreated] = useState<CreateTokenResponse | null>(null)
  const createToken = useCreateToken()
  const isRoot = useIsRoot()
  const schema = useMemo(() => createTokenSchema(t, tn), [t, tn])
  const {
    control,
    register,
    handleSubmit,
    formState,
    reset,
    getValues,
    setValue,
    watch,
  } = useForm<CreateTokenFormValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      name: '',
      expiration: '90',
      agentName: '',
      networks: '',
      abilities: ['read'],
      allowChanges: false,
      signInApprove: false,
      secretsReveal: false,
    },
  })

  const allowChanges = watch('allowChanges')

  const onSubmit = handleSubmit((values) => {
    const days = EXPIRATION_OPTIONS.find(
      (option) => option.value === values.expiration,
    )?.days
    const allowedNetworks = parseNetworkInput(values.networks).entries
    const abilities: TokenAbility[] = [
      ...values.abilities,
      ...(values.signInApprove ? [SIGN_IN_APPROVE] : []),
      ...(values.secretsReveal ? [SECRETS_REVEAL] : []),
    ]
    createToken.mutate(
      {
        name: values.name.trim(),
        abilities,
        ...(days ? { expires_in_days: days } : { no_expiry: true }),
        ...(values.agentName.trim()
          ? { agent: { name: values.agentName.trim() } }
          : {}),
        ...(allowedNetworks.length > 0
          ? { allowed_networks: allowedNetworks }
          : {}),
      },
      { onSuccess: setCreated },
    )
  })

  // Closing is the point of no return: the plaintext is never returned again.
  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      setCreated(null)
      reset()
      createToken.reset()
    }
  }

  return (
    <Dialog open={open} onOpenChange={handleOpenChange}>
      <DialogTrigger render={<Button />}>
        {t('tokens.create.title')}
      </DialogTrigger>
      <DialogContent className="sm:max-w-md">
        {created ? (
          <TokenCreatedView
            created={created}
            onDone={() => {
              handleOpenChange(false)
            }}
          />
        ) : (
          <CreateFlowShell
            icon={<KeyGlassIcon className="size-5 text-muted-foreground" />}
            title={t('tokens.create.title')}
            description={t('tokens.create.description')}
            steps={TOKEN_STEPS}
            currentStepIndex={0}
            onSubmit={(e) => {
              void onSubmit(e)
            }}
            error={createToken.isError ? createToken.error.message : null}
            submitLabel={t('tokens.create.submit')}
            submitPendingLabel={t('tokens.create.submitting')}
            pending={createToken.isPending}
          >
            <Field>
              <FieldLabel htmlFor="token-name">
                {t('tokens.create.name')}
              </FieldLabel>
              <Input
                id="token-name"
                placeholder={t('tokens.create.namePlaceholder')}
                {...register('name')}
              />
              <FieldError errors={[formState.errors.name]} />
            </Field>

            <Field>
              <FieldLabel htmlFor="token-expiration">
                {t('tokens.create.expiration')}
              </FieldLabel>
              <Controller
                control={control}
                name="expiration"
                render={({ field }) => (
                  <Select value={field.value} onValueChange={field.onChange}>
                    <SelectTrigger id="token-expiration" className="w-full">
                      <SelectValue />
                    </SelectTrigger>
                    <SelectContent>
                      {EXPIRATION_OPTIONS.filter(
                        (option) => isRoot || option.days !== undefined,
                      ).map((option) => (
                        <SelectItem key={option.value} value={option.value}>
                          {option.days === undefined
                            ? t('tokens.create.never')
                            : t('tokens.create.days', { count: option.days })}
                        </SelectItem>
                      ))}
                    </SelectContent>
                  </Select>
                )}
              />
              <FieldError errors={[formState.errors.expiration]} />
            </Field>

            <Field>
              <div className="flex items-center gap-1">
                <FieldLabel htmlFor="token-agent">
                  {t('tokens.create.agent')}
                </FieldLabel>
                <InfoTip label={t('tokens.create.agentTipLabel')}>
                  {t('tokens.create.agentTip')}
                </InfoTip>
              </div>
              <Input
                id="token-agent"
                placeholder={t('tokens.create.agentPlaceholder')}
                {...register('agentName')}
              />
              <FieldError errors={[formState.errors.agentName]} />
            </Field>

            <Field>
              <FieldLabel htmlFor="token-networks">
                {tn('field.label')}
              </FieldLabel>
              <Input
                id="token-networks"
                className="font-mono"
                autoComplete="off"
                spellCheck={false}
                placeholder={tn('field.placeholder')}
                aria-describedby="token-networks-hint"
                {...register('networks')}
              />
              <FieldDescription id="token-networks-hint" className="text-xs">
                {tn('field.hint')}
              </FieldDescription>
              <FieldError errors={[formState.errors.networks]} />
            </Field>

            <Controller
              control={control}
              name="allowChanges"
              render={({ field }) => (
                <Field orientation="horizontal">
                  <Switch
                    id="token-allow-changes"
                    checked={field.value}
                    onCheckedChange={(checked) => {
                      field.onChange(checked)
                      setValue(
                        'abilities',
                        checked ? ['read', 'write'] : ['read'],
                      )
                      if (!checked) {
                        setValue('signInApprove', false)
                        setValue('secretsReveal', false)
                      }
                    }}
                  />
                  <FieldContent>
                    <FieldLabel htmlFor="token-allow-changes">
                      {t('tokens.create.allowChanges')}
                    </FieldLabel>
                    <FieldDescription className="text-xs">
                      {field.value
                        ? t('tokens.create.allowChangesOn')
                        : t('tokens.create.readOnlyNote')}
                    </FieldDescription>
                  </FieldContent>
                </Field>
              )}
            />

            {allowChanges ? (
              <Alert variant="destructive">
                <AlertDescription>
                  {t('tokens.create.allowChangesWarning')}
                </AlertDescription>
              </Alert>
            ) : null}

            {allowChanges ? (
              <Controller
                control={control}
                name="abilities"
                render={({ field }) => (
                  <AbilitiesField
                    value={field.value}
                    onChange={field.onChange}
                    error={formState.errors.abilities}
                  />
                )}
              />
            ) : null}

            {allowChanges ? (
              <Controller
                control={control}
                name="signInApprove"
                render={({ field }) => (
                  <Field>
                    <FieldLabel>
                      <Field orientation="horizontal">
                        <Checkbox
                          checked={field.value}
                          onCheckedChange={(checked) => {
                            field.onChange(checked === true)
                            const current = getValues('expiration')
                            if (
                              checked === true &&
                              !SIGN_IN_APPROVE_EXPIRATIONS.some(
                                (e) => e === current,
                              )
                            ) {
                              setValue('expiration', '30')
                            }
                          }}
                        />
                        <FieldContent>
                          <FieldTitle>
                            {t('tokens.create.signInApprove')}
                          </FieldTitle>
                          <FieldDescription className="text-xs">
                            {t('tokens.create.signInApproveHint')}
                          </FieldDescription>
                        </FieldContent>
                      </Field>
                    </FieldLabel>
                    <FieldError errors={[formState.errors.signInApprove]} />
                  </Field>
                )}
              />
            ) : null}

            {allowChanges ? (
              <Controller
                control={control}
                name="secretsReveal"
                render={({ field }) => (
                  <Field>
                    <FieldLabel>
                      <Field orientation="horizontal">
                        <Checkbox
                          checked={field.value}
                          onCheckedChange={(checked) => {
                            field.onChange(checked === true)
                          }}
                        />
                        <FieldContent>
                          <FieldTitle>
                            {t('tokens.create.secretsReveal')}
                          </FieldTitle>
                          <FieldDescription className="text-xs">
                            {t('tokens.create.secretsRevealHint')}
                          </FieldDescription>
                        </FieldContent>
                      </Field>
                    </FieldLabel>
                    <FieldError errors={[formState.errors.secretsReveal]} />
                  </Field>
                )}
              />
            ) : null}
          </CreateFlowShell>
        )}
      </DialogContent>
    </Dialog>
  )
}

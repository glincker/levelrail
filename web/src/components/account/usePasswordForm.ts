import { zodResolver } from '@hookform/resolvers/zod'
import { useEffect, useMemo, type FormEvent } from 'react'
import { useForm, type UseFormReturn } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import type { TFunction } from 'i18next'
import { z } from 'zod'
import { useChangePassword } from '../../queries/account'
import { MIN_PASSWORD_LENGTH } from '../../lib/passwordStrength'

// The server checks the same rules and wins if the two drift.
function buildSchema(hasPassword: boolean, t: TFunction<'settings'>) {
  return z
    .object({
      currentPassword: hasPassword
        ? z.string().min(1, t('accountPage.password.currentRequired'))
        : z.string(),
      newPassword: z
        .string()
        .min(
          MIN_PASSWORD_LENGTH,
          t('accountPage.password.tooShort', { min: MIN_PASSWORD_LENGTH }),
        ),
      confirmPassword: z.string(),
    })
    .refine((data) => data.newPassword === data.confirmPassword, {
      message: t('accountPage.password.mismatch'),
      path: ['confirmPassword'],
    })
    .refine(
      (data) => !hasPassword || data.newPassword !== data.currentPassword,
      {
        message: t('accountPage.password.sameAsCurrent'),
        path: ['newPassword'],
      },
    )
}

type PasswordValues = z.infer<ReturnType<typeof buildSchema>>

export interface PasswordFormState {
  form: UseFormReturn<PasswordValues>
  onSubmit: (e: FormEvent) => void
  pending: boolean
  error: string | null
}

/** usePasswordForm holds the change password form, so its submit button can sit in a modal footer. */
export function usePasswordForm(
  hasPassword: boolean,
  onChanged: () => void,
): PasswordFormState {
  const { t } = useTranslation('settings')
  const change = useChangePassword()
  const schema = useMemo(() => buildSchema(hasPassword, t), [hasPassword, t])
  const form = useForm<PasswordValues>({
    resolver: zodResolver(schema),
    defaultValues: {
      currentPassword: '',
      newPassword: '',
      confirmPassword: '',
    },
  })
  // A server error describes the values that were sent, so editing them clears it.
  const { isError, reset } = change
  useEffect(() => {
    if (!isError) return
    const sub = form.watch(() => reset())
    return () => sub.unsubscribe()
  }, [form, isError, reset])
  const submit = form.handleSubmit((values) => {
    change.mutate(values, { onSuccess: onChanged })
  })
  return {
    form,
    onSubmit: (e) => {
      if (isError) reset()
      void submit(e)
    },
    pending: change.isPending,
    // The server answers "no session" and "wrong current password" alike on purpose, so its message is shown as is.
    error: change.error?.message ?? null,
  }
}

// ref: ea3701dbae15

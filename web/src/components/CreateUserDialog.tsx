import { useId, useState } from 'react'
import { zodResolver } from '@hookform/resolvers/zod'
import { Controller, useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { z } from 'zod'
import { TriangleAlertGlassIcon, UserPlusGlassIcon } from '@thesvg/ui-react'
import { ModalFooter, ModalShell } from '@/components/ui/modal-shell'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldError, FieldLabel } from '@/components/ui/field'
import { AbilitiesField } from './AbilitiesField'
import { RoleSelect } from './RoleSelect'
import { toast } from './ui/toast'
import { useCreateUser } from '../queries/users'
import { useRoles, roleForAbilities } from '../queries/roles'

// AbilityRoot-gated (POST /api/v1/auth/users, internal/api/users.go's
// handleCreateUser doc comment): the caller picks the new user's
// Abilities, so only a root user can reach this dialog's action, the
// same reasoning CreateTokenDialog's own abilities picker documents for
// tokens. Every route this dialog's trigger appears on already requires
// a root session to load the Users page's edit affordances in the first
// place, but the server enforces this regardless.
const createUserSchema = z.object({
  email: z.string().trim().min(1, 'createUser.emailRequired'),
  displayName: z.string().trim(),
  password: z.string().min(8, 'createUser.passwordShort'),
  abilities: z
    .array(
      z.enum([
        'read',
        'read:sensitive',
        'write',
        'write:sensitive',
        'deploy',
        'root',
      ]),
    )
    .min(1, 'createUser.abilitiesRequired'),
})

type CreateUserFormValues = z.infer<typeof createUserSchema>

export function CreateUserDialog() {
  const { t } = useTranslation('iam')
  const formId = useId()
  const [open, setOpen] = useState(false)
  const createUser = useCreateUser()
  const { data: roles } = useRoles()
  const { control, register, handleSubmit, formState, reset } =
    useForm<CreateUserFormValues>({
      resolver: zodResolver(createUserSchema),
      defaultValues: {
        email: '',
        displayName: '',
        password: '',
        abilities: [],
      },
    })

  function handleOpenChange(next: boolean) {
    setOpen(next)
    if (!next) {
      reset()
      createUser.reset()
    }
  }

  const onSubmit = handleSubmit((values) => {
    // A curated role match sends `role` (server-resolved, roles.go),
    // otherwise the hand-picked `abilities` list: whichever the current
    // checkbox state actually represents, RoleSelect's own derivation.
    const matchedRole = roleForAbilities(roles, values.abilities)
    createUser.mutate(
      {
        email: values.email.trim(),
        ...(values.displayName.trim()
          ? { display_name: values.displayName.trim() }
          : {}),
        password: values.password,
        ...(matchedRole
          ? { role: matchedRole.name }
          : { abilities: values.abilities }),
      },
      {
        onSuccess: (user) => {
          handleOpenChange(false)
          toast.add({
            title: t('createUser.created', { email: user.email }),
            type: 'success',
          })
        },
      },
    )
  })

  return (
    <>
      <Button
        onClick={() => {
          handleOpenChange(true)
        }}
      >
        <UserPlusGlassIcon size="1.4em" />
        {t('createUser.title')}
      </Button>
      <ModalShell
        open={open}
        onOpenChange={handleOpenChange}
        size="sm"
        title={
          <span className="flex items-center gap-2">
            <UserPlusGlassIcon className="size-5 text-muted-foreground" />
            {t('createUser.title')}
          </span>
        }
        subtitle={t('createUser.subtitle')}
        focusBody
      >
        <div className="grid gap-4">
          <form
            id={formId}
            onSubmit={(e) => {
              void onSubmit(e)
            }}
            className="space-y-4"
          >
            <Field>
              <FieldLabel htmlFor="new-user-email">
                {t('createUser.email')}
              </FieldLabel>
              <Input
                id="new-user-email"
                type="email"
                placeholder={t('createUser.emailPlaceholder')}
                {...register('email')}
              />
              <FieldError
                errors={
                  formState.errors.email?.message
                    ? [{ message: t(formState.errors.email.message) }]
                    : undefined
                }
              />
            </Field>

            <Field>
              <FieldLabel htmlFor="new-user-display-name">
                {t('createUser.displayName')}
              </FieldLabel>
              <Input
                id="new-user-display-name"
                placeholder={t('createUser.displayNamePlaceholder')}
                {...register('displayName')}
              />
            </Field>

            <Field>
              <FieldLabel htmlFor="new-user-password">
                {t('createUser.password')}
              </FieldLabel>
              <Input
                id="new-user-password"
                type="password"
                autoComplete="new-password"
                {...register('password')}
              />
              <FieldError
                errors={
                  formState.errors.password?.message
                    ? [{ message: t(formState.errors.password.message) }]
                    : undefined
                }
              />
            </Field>

            <Controller
              control={control}
              name="abilities"
              render={({ field }) => (
                <div className="space-y-4">
                  <RoleSelect
                    roles={roles}
                    abilities={field.value}
                    onChange={field.onChange}
                  />
                  <AbilitiesField
                    value={field.value}
                    onChange={field.onChange}
                    error={
                      formState.errors.abilities?.message
                        ? { message: t(formState.errors.abilities.message) }
                        : undefined
                    }
                  />
                </div>
              )}
            />

            {createUser.isError ? (
              <Alert variant="destructive">
                <TriangleAlertGlassIcon
                  className="text-tone-warning"
                  size="1.7em"
                />
                <AlertDescription>{createUser.error.message}</AlertDescription>
              </Alert>
            ) : null}

            <ModalFooter>
              <Button
                type="submit"
                form={formId}
                disabled={createUser.isPending}
              >
                {createUser.isPending
                  ? t('createUser.creating')
                  : t('createUser.submit')}
              </Button>
            </ModalFooter>
          </form>
        </div>
      </ModalShell>
    </>
  )
}

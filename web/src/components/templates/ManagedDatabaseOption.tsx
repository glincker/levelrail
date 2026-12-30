import { isHeld } from '../../lib/heldAction'
import { PendingApprovalNotice } from '../PendingApprovalNotice'
import { useState } from 'react'
import { useNavigate } from '@tanstack/react-router'
import { useTranslation } from 'react-i18next'
import { RocketGlassIcon } from '@thesvg/ui-react'
import { useInstallTemplate } from '../../queries/composeStack'
import type { TemplateManagedDatabase } from '../../types/compose'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import { Input } from '@/components/ui/input'
import { Field, FieldHint, FieldLabel } from '@/components/ui/field'
import { Switch } from '@/components/ui/switch'
import { toast } from '@/components/ui/toast'

const ENGINE_NAMES: Record<string, string> = {
  postgres: 'PostgreSQL',
  mysql: 'MySQL',
  mariadb: 'MariaDB',
}

function DatabaseNameField({
  value,
  onChange,
}: {
  value: string
  onChange: (value: string) => void
}) {
  const { t } = useTranslation('templates')
  return (
    <Field>
      <FieldLabel htmlFor="template-database-name">
        {t('managedDb.nameLabel')}
      </FieldLabel>
      <Input
        id="template-database-name"
        value={value}
        onChange={(e) => {
          onChange(e.target.value.trim().toLowerCase())
        }}
      />
      <FieldHint>{t('managedDb.nameHint')}</FieldHint>
    </Field>
  )
}

/** Opt-in switch of the install form: the bundled database container stays the default. */
export function ManagedDatabaseField({
  database,
  enabled,
  name,
  onChange,
}: {
  database: TemplateManagedDatabase
  enabled: boolean
  name: string
  onChange: (enabled: boolean, name: string) => void
}) {
  const { t } = useTranslation('templates')
  const engine = ENGINE_NAMES[database.engine] ?? database.engine
  const label = t('managedDb.managed', { engine, version: database.version })
  return (
    <section className="space-y-3" aria-labelledby="template-database">
      <h3
        id="template-database"
        className="text-sm font-medium text-foreground"
      >
        {t('managedDb.title')}
      </h3>
      <div className="flex items-start gap-3">
        <Switch
          id="template-managed-database"
          checked={enabled}
          onCheckedChange={(checked) => {
            onChange(checked, name)
          }}
          aria-label={label}
        />
        <label
          htmlFor="template-managed-database"
          className="min-w-0 text-sm text-muted-foreground"
        >
          <span className="block font-medium text-foreground">
            {enabled ? label : t('managedDb.bundled')}
          </span>
          {enabled
            ? t('managedDb.managedHint', { service: database.service })
            : t('managedDb.bundledHint')}
        </label>
      </div>
      {enabled ? (
        <DatabaseNameField
          value={name}
          onChange={(next) => {
            onChange(enabled, next)
          }}
        />
      ) : null}
    </section>
  )
}

/** Managed install for a template without an install form. */
export function ManagedDatabaseDeploy({
  templateId,
  database,
}: {
  templateId: string
  database: TemplateManagedDatabase
}) {
  const { t } = useTranslation('templates')
  const navigate = useNavigate()
  const install = useInstallTemplate(templateId)
  const [name, setName] = useState('')
  const engine = ENGINE_NAMES[database.engine] ?? database.engine

  const deploy = () => {
    install.mutate(
      { managed_database: true, database_name: name || undefined },
      {
        onSuccess: (res) => {
          toast.add({
            title: t('form.success', { app: res.app_id }),
            type: 'success',
          })
          const first = res.services[0]
          if (first) {
            void navigate({
              to: '/apps/$name/services',
              params: { name: first.name },
            })
          }
        },
      },
    )
  }

  return (
    <section className="space-y-3 rounded-xl border border-border bg-card p-4 sm:p-5">
      <h2 className="text-base font-semibold text-foreground">
        {t('managedDb.managed', { engine, version: database.version })}
      </h2>
      <p className="text-sm text-muted-foreground">
        {t('managedDb.managedHint', { service: database.service })}
      </p>
      <DatabaseNameField value={name} onChange={setName} />
      {isHeld(install.error) ? (
        <PendingApprovalNotice />
      ) : install.isError ? (
        <Alert variant="destructive">
          <AlertDescription>{install.error.message}</AlertDescription>
        </Alert>
      ) : null}
      <Button type="button" onClick={deploy} disabled={install.isPending}>
        <RocketGlassIcon size="1.4em" aria-hidden="true" />
        {install.isPending ? t('form.deploying') : t('managedDb.deploy')}
      </Button>
    </section>
  )
}

// ref: df459303d455

import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import i18n from 'i18next'
import { Trans, useTranslation } from 'react-i18next'
import { zodResolver } from '@hookform/resolvers/zod'
import { useForm } from 'react-hook-form'
import { z } from 'zod'
import { Link } from '@tanstack/react-router'
import {
  ChartLineGlassIcon,
  CheckGlassIcon,
  CopyGlassIcon,
  LinkGlassIcon,
} from '@thesvg/ui-react'
import type { ObservabilitySettings } from '../queries/observabilitySettings'
import { useUpdateObservabilitySettings } from '../queries/observabilitySettings'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import {
  Field,
  FieldDescription,
  FieldError,
  FieldLabel,
} from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { StickySaveBar } from '@/components/ui/sticky-save-bar'
import { toast } from '@/components/ui/toast'
import { serverUrl, useServerBase } from '../lib/serverAddress'
import { grafanaBundle } from '../lib/grafanaBundle'
import { downloadText } from '../lib/sqlConsole/export'

// Read-only, server-generated: the real address this build serves,
// mirroring DatabasePublicAccessCard's copy-row idiom (code block + a
// Copy button that flips to a checkmark for 1 render, no toast needed
// since the row itself is the confirmation).
export function RemoteReadConnectionCard({
  settings,
}: {
  settings: ObservabilitySettings
}) {
  const [copied, setCopied] = useState(false)
  const { t } = useTranslation('observability')
  const { base } = useServerBase()
  const remoteReadURL = serverUrl(base, settings.remote_read_path)

  function copyURL() {
    void copyText(remoteReadURL, () => {
      setCopied(true)
    })
  }

  function downloadBundle() {
    for (const file of grafanaBundle(serverUrl(base, '/'))) {
      downloadText(file.name, file.mime, file.text)
    }
  }

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <ChartLineGlassIcon className="size-5" />
          {t('settingsCard.remoteRead')}
        </CardTitle>
        <CardDescription>
          {t('settingsCard.remoteReadDescription')}
        </CardDescription>
      </CardHeader>
      <CardContent className="space-y-4">
        <Field>
          <FieldLabel htmlFor="remote-read-url">
            {t('settingsCard.remoteReadUrl')}
          </FieldLabel>
          <div className="flex items-center gap-2 rounded-lg border border-input bg-muted/50 p-2">
            <code
              id="remote-read-url"
              className="min-w-0 flex-1 overflow-x-auto text-xs break-all"
            >
              {remoteReadURL}
            </code>
            <Button type="button" size="sm" variant="outline" onClick={copyURL}>
              {copied ? (
                <CheckGlassIcon size="1.4em" />
              ) : (
                <CopyGlassIcon size="1.4em" />
              )}
              {copied ? t('settingsCard.copied') : t('settingsCard.copy')}
            </Button>
          </div>
          <FieldDescription>
            {t('settingsCard.remoteReadHint')}
          </FieldDescription>
        </Field>
        <Field>
          <Button
            type="button"
            variant="outline"
            className="self-start"
            onClick={downloadBundle}
          >
            {t('grafanaBundle.download')}
          </Button>
          <FieldDescription>{t('grafanaBundle.hint')}</FieldDescription>
        </Field>
        <Alert>
          <AlertDescription>
            <Trans
              t={t}
              i18nKey="settingsCard.tokenNotice"
              components={{
                code: <code />,
                tokens: (
                  <Link
                    to="/settings/tokens"
                    className="underline underline-offset-4"
                  />
                ),
              }}
            />
          </AlertDescription>
        </Alert>
      </CardContent>
    </Card>
  )
}

const observabilitySettingsSchema = z.object({
  externalDashboardUrl: z
    .string()
    .trim()
    .superRefine((v, ctx) => {
      if (v !== '' && !/^https?:\/\/.+/.test(v)) {
        ctx.addIssue({
          code: 'custom',
          message: i18n.t('observability:settingsCard.urlInvalid'),
        })
      }
    }),
})

type ObservabilitySettingsFormValues = z.infer<
  typeof observabilitySettingsSchema
>

// The external dashboard link: a plain URL an operator sets once,
// pointing at wherever they already run Grafana. Plain link only, no
// embedding, no iframe, no SSO proxying, consumed by ViewInGrafanaLink
// next to the existing metrics charts on app/node detail pages.
export function ObservabilitySettingsCard({
  settings,
}: {
  settings: ObservabilitySettings
}) {
  const { t } = useTranslation('observability')
  const updateSettings = useUpdateObservabilitySettings()
  const { register, handleSubmit, formState, reset } =
    useForm<ObservabilitySettingsFormValues>({
      resolver: zodResolver(observabilitySettingsSchema),
      values: { externalDashboardUrl: settings.external_dashboard_url },
    })

  const onSubmit = handleSubmit((values) => {
    updateSettings.mutate(
      { external_dashboard_url: values.externalDashboardUrl },
      {
        onSuccess: () => {
          toast.add({ title: t('settingsCard.saved'), type: 'success' })
        },
      },
    )
  })

  return (
    <Card>
      <CardHeader>
        <CardTitle className="flex items-center gap-2">
          <LinkGlassIcon className="size-5" />
          {t('settingsCard.dashboardTitle')}
        </CardTitle>
        <CardDescription>
          {t('settingsCard.dashboardDescription')}
        </CardDescription>
      </CardHeader>
      <CardContent>
        <form
          onSubmit={(e) => {
            void onSubmit(e)
          }}
          // The input's own type="url" otherwise lets the browser's native
          // constraint validation block submission before zod ever runs,
          // showing its generic "enter a URL" tooltip instead of this
          // form's own, more specific error message.
          noValidate
          className="space-y-4"
        >
          <Field>
            <FieldLabel htmlFor="external-dashboard-url">
              {t('settingsCard.dashboardUrl')}
            </FieldLabel>
            <Input
              id="external-dashboard-url"
              type="url"
              placeholder="https://grafana.example.internal"
              {...register('externalDashboardUrl')}
            />
            <FieldError errors={[formState.errors.externalDashboardUrl]} />
            <FieldDescription>
              {t('settingsCard.dashboardHint')}
            </FieldDescription>
          </Field>

          <StickySaveBar
            dirtyCount={Object.keys(formState.dirtyFields).length}
            saving={updateSettings.isPending}
            onSave={() => {
              void onSubmit()
            }}
            onDiscard={() => {
              reset()
            }}
          />
          {updateSettings.isError ? (
            <Alert variant="destructive">
              <AlertDescription>
                {updateSettings.error.message}
              </AlertDescription>
            </Alert>
          ) : null}
        </form>
      </CardContent>
    </Card>
  )
}

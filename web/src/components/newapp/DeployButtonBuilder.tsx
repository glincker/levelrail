import { copyText } from '@/lib/clipboard'
import { useState } from 'react'
import { CheckGlassIcon, CopyGlassIcon } from '@thesvg/ui-react'
import { Button } from '@/components/ui/button'
import { Field, FieldError, FieldHint, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { NativeSelect } from '@/components/ui/native-select'
import { SegmentedControl } from '@/components/ui/segmented-control'
import { Textarea } from '@/components/ui/textarea'
import { useUntypedNamespaceT } from '@/i18n/untypedNamespaceT'
import {
  DEPLOY_BUTTON_BADGE,
  buildDeployButtonUrl,
  deployButtonHtml,
  deployButtonMarkdown,
} from '../../lib/deployLink'
import {
  buildRepoLinkUrl,
  repoLinkHtml,
  repoLinkMarkdown,
} from '../../lib/deployRepoLink'
import { useServiceTemplates } from '../../queries/serviceTemplates'
import { useServerBase } from '../../lib/serverAddress'

type Mode = 'template' | 'repo' | 'image'

/** Builds a "Deploy to Levelrail" README snippet for a template, a git repo or an image. */
export default function DeployButtonBuilder() {
  const t = useUntypedNamespaceT('newApp')
  const templates = useServiceTemplates()
  const catalog = templates.data ?? []
  const [picked, setPicked] = useState<Mode | null>(null)
  // Template is the recommended start once the catalog has loaded.
  const mode: Mode = picked ?? (catalog.length > 0 ? 'template' : 'image')
  const [template, setTemplate] = useState('')
  const [repo, setRepo] = useState('')
  const [branch, setBranch] = useState('')
  const [image, setImage] = useState('')
  const [name, setName] = useState('')
  const [port, setPort] = useState('')
  const [env, setEnv] = useState('')
  const [health, setHealth] = useState('')
  const [copied, setCopied] = useState<'md' | 'html' | null>(null)

  const { base: origin } = useServerBase()
  const templateId = template !== '' ? template : (catalog[0]?.id ?? '')
  let built: { url: string | null; invalid: string[] }
  let touched: boolean
  if (mode === 'image') {
    touched =
      image !== '' || name !== '' || port !== '' || env !== '' || health !== ''
    built = buildDeployButtonUrl({ image, name, port, env, health })
  } else if (mode === 'repo') {
    touched = repo !== '' || branch !== '' || name !== '' || port !== ''
    built = buildRepoLinkUrl(origin, { repo, branch, name, port, env })
  } else {
    touched = true
    built =
      templateId === ''
        ? { url: null, invalid: ['template'] }
        : buildRepoLinkUrl(origin, { template: templateId })
  }
  const url = built.url
  const alt = t('deployButton.alt')
  const markdown =
    url === null
      ? ''
      : mode === 'image'
        ? deployButtonMarkdown(url)
        : repoLinkMarkdown(alt, url)
  const html =
    url === null
      ? ''
      : mode === 'image'
        ? deployButtonHtml(url)
        : repoLinkHtml(alt, url)
  const bad = (k: string) => touched && built.invalid.includes(k)

  const copy = (kind: 'md' | 'html') => {
    void copyText(kind === 'md' ? markdown : html, () => {
      setCopied(kind)
      window.setTimeout(() => {
        setCopied(null)
      }, 2000)
    })
  }

  const nameField = (
    <Field>
      <FieldLabel htmlFor="db-name">{t('deployButton.name')}</FieldLabel>
      <Input
        id="db-name"
        placeholder={t('deployButton.namePlaceholder')}
        value={name}
        onChange={(e) => {
          setName(e.target.value)
        }}
      />
      {bad('name') ? (
        <FieldError>{t('deployLink.errors.name')}</FieldError>
      ) : null}
    </Field>
  )
  const portField = (
    <Field>
      <FieldLabel htmlFor="db-port">{t('deployButton.port')}</FieldLabel>
      <Input
        id="db-port"
        inputMode="numeric"
        placeholder="3000"
        value={port}
        onChange={(e) => {
          setPort(e.target.value)
        }}
      />
      {bad('port') ? (
        <FieldError>{t('deployLink.errors.port')}</FieldError>
      ) : null}
    </Field>
  )
  const envField = (
    <Field>
      <FieldLabel htmlFor="db-env">{t('deployButton.env')}</FieldLabel>
      <Textarea
        id="db-env"
        className="font-mono"
        rows={2}
        placeholder="DATABASE_URL, SESSION_KEY"
        value={env}
        onChange={(e) => {
          setEnv(e.target.value)
        }}
      />
      <FieldHint>{t('deployButton.envHint')}</FieldHint>
      {bad('env') ? (
        <FieldError>{t('deployButton.envError')}</FieldError>
      ) : null}
    </Field>
  )

  return (
    <section className="@container w-full space-y-4 rounded-lg border p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="min-w-0 flex-1 basis-64">
          <h2 className="text-base font-medium">{t('deployButton.title')}</h2>
          <p className="text-sm text-muted-foreground">
            {t('deployButton.description')}
          </p>
        </div>
        <SegmentedControl
          aria-label={t('deployButton.mode')}
          value={mode}
          onValueChange={setPicked}
          options={[
            { value: 'template', label: t('deployButton.modeTemplate') },
            { value: 'repo', label: t('deployButton.modeRepo') },
            { value: 'image', label: t('deployButton.modeImage') },
          ]}
        />
      </div>

      {mode === 'template' ? (
        <Field>
          <FieldLabel htmlFor="db-template">
            {t('deployButton.template')}
          </FieldLabel>
          <NativeSelect
            id="db-template"
            className="w-full"
            value={templateId}
            onChange={(e) => {
              setTemplate(e.target.value)
            }}
          >
            {catalog.map((x) => (
              <option key={x.id} value={x.id}>
                {x.name}
              </option>
            ))}
          </NativeSelect>
          <FieldHint>{t('deployButton.templateHint')}</FieldHint>
        </Field>
      ) : null}

      {mode === 'repo' ? (
        <>
          <div className="grid gap-4 @md:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="db-repo">
                {t('deployButton.repo')}
              </FieldLabel>
              <Input
                id="db-repo"
                className="font-mono"
                placeholder="https://github.com/you/app"
                value={repo}
                onChange={(e) => {
                  setRepo(e.target.value)
                }}
              />
              {bad('repo') ? (
                <FieldError>{t('deployButton.errors.repo')}</FieldError>
              ) : null}
            </Field>
            <Field>
              <FieldLabel htmlFor="db-branch">
                {t('deployButton.branch')}
              </FieldLabel>
              <Input
                id="db-branch"
                className="font-mono"
                placeholder="main"
                value={branch}
                onChange={(e) => {
                  setBranch(e.target.value)
                }}
              />
              {bad('branch') ? (
                <FieldError>{t('deployButton.errors.branch')}</FieldError>
              ) : null}
            </Field>
            {nameField}
            {portField}
          </div>
          {envField}
        </>
      ) : null}

      {mode === 'image' ? (
        <>
          <div className="grid gap-4 @md:grid-cols-2">
            <Field>
              <FieldLabel htmlFor="db-image">
                {t('deployButton.image')}
              </FieldLabel>
              <Input
                id="db-image"
                className="font-mono"
                placeholder="ghcr.io/you/app:latest"
                value={image}
                onChange={(e) => {
                  setImage(e.target.value)
                }}
              />
              {bad('image') ? (
                <FieldError>{t('deployLink.errors.image')}</FieldError>
              ) : null}
            </Field>
            {nameField}
            {portField}
            <Field>
              <FieldLabel htmlFor="db-health">
                {t('deployButton.health')}
              </FieldLabel>
              <Input
                id="db-health"
                className="font-mono"
                placeholder="/healthz"
                value={health}
                onChange={(e) => {
                  setHealth(e.target.value)
                }}
              />
              {bad('health') ? (
                <FieldError>{t('deployLink.errors.health')}</FieldError>
              ) : null}
            </Field>
          </div>
          {envField}
        </>
      ) : null}

      {markdown !== '' ? (
        <div className="space-y-3">
          <img
            src={DEPLOY_BUTTON_BADGE}
            alt={t('deployButton.preview')}
            className="h-10 w-auto max-w-full"
          />
          <SnippetRow
            label={t('deployButton.snippet')}
            text={markdown}
            copyLabel={t('deployButton.copy')}
            copiedLabel={t('deployButton.copied')}
            done={copied === 'md'}
            onCopy={() => {
              copy('md')
            }}
          />
          <SnippetRow
            label={t('deployButton.htmlSnippet')}
            text={html}
            copyLabel={t('deployButton.copyHtml')}
            copiedLabel={t('deployButton.copied')}
            done={copied === 'html'}
            onCopy={() => {
              copy('html')
            }}
          />
        </div>
      ) : null}
    </section>
  )
}

function SnippetRow({
  label,
  text,
  copyLabel,
  copiedLabel,
  done,
  onCopy,
}: {
  label: string
  text: string
  copyLabel: string
  copiedLabel: string
  done: boolean
  onCopy: () => void
}) {
  return (
    <div className="flex flex-wrap items-start gap-2">
      <pre
        className="min-w-0 flex-1 basis-64 overflow-x-auto rounded-md bg-muted p-3 font-mono text-xs break-all whitespace-pre-wrap"
        aria-label={label}
      >
        {text}
      </pre>
      <Button type="button" variant="outline" size="sm" onClick={onCopy}>
        {done ? (
          <CheckGlassIcon size="1.4em" aria-hidden />
        ) : (
          <CopyGlassIcon size="1.4em" aria-hidden />
        )}
        {done ? copiedLabel : copyLabel}
      </Button>
    </div>
  )
}

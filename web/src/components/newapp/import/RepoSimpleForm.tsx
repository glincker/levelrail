import { lazy, Suspense, useState } from 'react'
import { DraftBanner } from '../../DraftBanner'
import { useDraft } from '../../../hooks/useDraft'
import { useTranslation } from 'react-i18next'
import { PlusGlassIcon } from '@thesvg/ui-react'
import { Alert, AlertDescription } from '@/components/ui/alert'
import { Button } from '@/components/ui/button'
import {
  Collapsible,
  CollapsiblePanel,
  CollapsibleTrigger,
} from '@/components/ui/collapsible'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import {
  Select,
  SelectContent,
  SelectItem,
  SelectTrigger,
  SelectValue,
} from '@/components/ui/select'
import {
  editsFromForm,
  isValidDomain,
  neededEnvKeys,
  validateAppName,
  type SimpleFormValues,
} from '../../../lib/repoImport'
import {
  ENV_KEY_PATTERN,
  SECRET_KEY,
  type DatabaseEdit,
  type NewAppEdits,
} from '../../../lib/newApp'
import { DatabaseSection } from './DatabaseSection'
import type { ImportAnalysis } from '../../../queries/importAnalyze'
import { DeployOptions } from './DeployOptions'
import { AppMemoryCards } from '../../AppMemoryCards'
import {
  DEFAULT_DEPLOY_OPTIONS,
  type DeployOptionsValue,
} from '../../../lib/deployOptions'
import { TruncatedText } from '@/components/ui/TruncatedText'
import { appNameProblem } from '../../../lib/appName'
import { AppNameHint } from '../../AppNameHint'

const EnvPaste = lazy(() => import('../EnvPaste'))

const BUILD_TYPES = ['railpack', 'dockerfile', 'static'] as const

interface ExtraVar {
  id: number
  key: string
  value: string
}

/** The short form: name, needed variables, address, and one Deploy button. */
export function RepoSimpleForm({
  analysis,
  branch,
  initialName,
  deployOnPush,
  takenNames,
  deploying,
  failure,
  advancedOpen,
  onAdvancedOpen,
  onSubmit,
}: {
  analysis: ImportAnalysis
  branch: string
  initialName: string
  /** Set from Git settings, so the form does not ask twice. */
  deployOnPush: boolean
  takenNames: ReadonlySet<string>
  deploying: boolean
  failure: string | null
  advancedOpen: boolean
  onAdvancedOpen: (open: boolean) => void
  onSubmit: (edits: NewAppEdits) => void
}) {
  const { t } = useTranslation('newApp')
  const needed = neededEnvKeys(analysis)
  const draft = useDraft<{
    name: string
    env: Record<string, string>
    customDomain: string
  }>(`repo-simple:${initialName}`, {
    name: initialName,
    env: {},
    customDomain: '',
  })
  const { name, env, customDomain } = draft.value
  const [extra, setExtra] = useState<ExtraVar[]>([])
  const [customClicked, setCustomClicked] = useState(false)
  const customOpen = customClicked || customDomain.trim() !== ''
  const [advanced, setAdvanced] = useState<SimpleFormValues['advanced']>({})
  const detectedMiB = Math.max(1, Math.round(analysis.memory.bytes / 1_048_576))
  const [memory, setMemory] = useState(String(detectedMiB))
  const [submitted, setSubmitted] = useState(false)
  const [databases, setDatabases] = useState<DatabaseEdit[] | null>(null)
  const [options, setOptions] = useState<DeployOptionsValue>(
    DEFAULT_DEPLOY_OPTIONS,
  )

  const nameError = validateAppName(name, takenNames)
  const domainError =
    customOpen && customDomain.trim() !== '' && !isValidDomain(customDomain)
  const missing = needed.filter((k) => (env[k.key] ?? '').trim() === '')
  const badKey = extra.some(
    (v) => v.key.trim() !== '' && !ENV_KEY_PATTERN.test(v.key.trim()),
  )
  const valid =
    nameError === null && !domainError && missing.length === 0 && !badKey

  const builder = t(
    `import.builders.${advanced.buildType ?? analysis.build.type}`,
    {
      defaultValue: analysis.build.type,
    },
  )
  const target =
    customOpen && customDomain.trim() !== ''
      ? customDomain.trim()
      : t('import.form.freeAddress')

  function addPasted(entries: { key: string; value: string }[]) {
    const required = new Set(needed.map((k) => k.key))
    const filled = { ...env }
    const rows = new Map(extra.map((x) => [x.key.trim(), x]))
    entries.forEach(({ key, value }, i) => {
      if (required.has(key)) filled[key] = value
      else rows.set(key, { id: Date.now() + i, key, value })
    })
    draft.update({ env: filled })
    setExtra([...rows.values()])
  }

  function submit() {
    setSubmitted(true)
    if (!valid || deploying) return
    const allEnv = { ...env }
    for (const v of extra)
      if (v.key.trim() !== '') allEnv[v.key.trim()] = v.value
    const edits = editsFromForm(analysis, {
      name,
      env: allEnv,
      customDomain: customOpen ? customDomain : '',
      advanced: { ...advanced, memoryMb: num(memory) },
    })
    const merged = {
      ...edits,
      healthPath: options.healthPath.trim() || edits.healthPath,
      deployOptions: { ...options, deployOnPush },
    }
    onSubmit(databases ? { ...merged, databases } : merged)
  }

  const num = (v: string) => {
    const n = Number(v)
    return v.trim() === '' || !(n > 0) ? undefined : n
  }

  return (
    <form
      noValidate
      className="min-w-0 space-y-5"
      onSubmit={(e) => {
        e.preventDefault()
        submit()
      }}
    >
      <DraftBanner draft={draft} />
      <Field>
        <FieldLabel htmlFor="repo-app-name">{t('import.form.name')}</FieldLabel>
        <Input
          id="repo-app-name"
          value={name}
          autoComplete="off"
          spellCheck={false}
          aria-invalid={submitted && nameError !== null}
          aria-describedby="repo-app-name-msg"
          onChange={(e) => {
            draft.update({ name: e.target.value.toLowerCase() })
          }}
        />
        <FieldDescription id="repo-app-name-msg">
          {appNameProblem(name)
            ? null
            : nameError !== null && (submitted || name !== '')
              ? t(`import.form.nameError.${nameError}`)
              : t('import.form.nameFree')}
        </FieldDescription>
        <AppNameHint
          value={name}
          onUse={(next) => {
            draft.update({ name: next })
          }}
        />
      </Field>

      {needed.length > 0 || extra.length > 0 ? (
        <fieldset className="min-w-0 space-y-3">
          <legend className="text-sm font-medium text-foreground">
            {t('import.form.env')}
          </legend>
          {needed.map((k) => (
            <Field key={k.key}>
              <FieldLabel htmlFor={`repo-env-${k.key}`}>
                <code className="font-mono text-xs">{k.key}</code>
              </FieldLabel>
              <Input
                id={`repo-env-${k.key}`}
                type={k.secret || SECRET_KEY.test(k.key) ? 'password' : 'text'}
                autoComplete="off"
                value={env[k.key] ?? ''}
                aria-invalid={submitted && (env[k.key] ?? '').trim() === ''}
                onChange={(e) => {
                  draft.update({ env: { ...env, [k.key]: e.target.value } })
                }}
              />
              {submitted && (env[k.key] ?? '').trim() === '' ? (
                <FieldDescription>
                  {t('import.form.envRequired')}
                </FieldDescription>
              ) : null}
            </Field>
          ))}
          {extra.map((v) => (
            <div key={v.id} className="flex min-w-0 flex-col gap-2 sm:flex-row">
              <Input
                aria-label={t('import.form.varName')}
                placeholder="KEY"
                value={v.key}
                className="min-w-0 font-mono sm:w-56"
                onChange={(e) => {
                  setExtra(
                    extra.map((x) =>
                      x.id === v.id ? { ...x, key: e.target.value } : x,
                    ),
                  )
                }}
              />
              <Input
                aria-label={t('import.form.varValue')}
                type={SECRET_KEY.test(v.key) ? 'password' : 'text'}
                autoComplete="off"
                value={v.value}
                className="min-w-0 sm:flex-1"
                onChange={(e) => {
                  setExtra(
                    extra.map((x) =>
                      x.id === v.id ? { ...x, value: e.target.value } : x,
                    ),
                  )
                }}
              />
            </div>
          ))}
        </fieldset>
      ) : null}
      <Button
        type="button"
        size="sm"
        variant="outline"
        onClick={() => {
          setExtra([
            ...extra,
            { id: Date.now() + extra.length, key: '', value: '' },
          ])
        }}
      >
        <PlusGlassIcon aria-hidden="true" className="size-5" />
        {t('import.form.addVar')}
      </Button>
      <Suspense fallback={null}>
        <EnvPaste onAdd={addPasted} />
      </Suspense>
      {badKey ? (
        <p role="alert" className="text-sm text-tone-danger">
          {t('envPaste.badKey')}
        </p>
      ) : null}

      <DatabaseSection
        analysis={analysis}
        appName={name}
        onChange={setDatabases}
      />

      <Field>
        <FieldLabel>{t('import.form.domain')}</FieldLabel>
        {customOpen ? (
          <>
            <Input
              value={customDomain}
              placeholder={t('import.form.domainPlaceholder')}
              aria-label={t('import.form.domain')}
              aria-invalid={domainError}
              autoComplete="off"
              onChange={(e) => {
                draft.update({ customDomain: e.target.value })
              }}
            />
            <FieldDescription>
              {domainError
                ? t('import.form.domainError')
                : t('import.form.domainHint')}
            </FieldDescription>
          </>
        ) : (
          <div className="flex min-w-0 flex-wrap items-center gap-2 text-sm">
            <TruncatedText
              as="span"
              text={analysis.domain.value || t('import.form.freeAddress')}
              className="min-w-0 truncate text-foreground"
            />
            <Button
              type="button"
              size="sm"
              variant="ghost"
              onClick={() => {
                setCustomClicked(true)
              }}
            >
              {t('import.form.customDomain')}
            </Button>
          </div>
        )}
      </Field>

      <Field>
        <FieldLabel>{t('import.form.size')}</FieldLabel>
        <AppMemoryCards
          value={num(memory) ?? detectedMiB}
          detectedMiB={detectedMiB}
          onChange={(next) => {
            setMemory(String(next))
          }}
        />
      </Field>

      <DeployOptions
        analysis={analysis}
        branch={branch}
        value={options}
        onChange={setOptions}
        hidePush
      />

      <Collapsible open={advancedOpen} onOpenChange={onAdvancedOpen}>
        <CollapsibleTrigger
          render={<Button type="button" variant="outline" size="sm" />}
        >
          {t('import.form.advanced')}
        </CollapsibleTrigger>
        <CollapsiblePanel className="grid gap-3 pt-3 sm:grid-cols-2">
          <Field>
            <FieldLabel htmlFor="repo-adv-port">
              {t('import.form.port')}
            </FieldLabel>
            <Input
              id="repo-adv-port"
              inputMode="numeric"
              defaultValue={
                analysis.port.value > 0 ? String(analysis.port.value) : ''
              }
              onChange={(e) => {
                setAdvanced({ ...advanced, port: num(e.target.value) })
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="repo-adv-health">
              {t('import.form.health')}
            </FieldLabel>
            <Input
              id="repo-adv-health"
              defaultValue={analysis.health.value}
              onChange={(e) => {
                setAdvanced({
                  ...advanced,
                  healthPath: e.target.value || undefined,
                })
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="repo-adv-mem">
              {t('import.form.memory')}
            </FieldLabel>
            <Input
              id="repo-adv-mem"
              inputMode="numeric"
              value={memory}
              onChange={(e) => {
                setMemory(e.target.value)
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="repo-adv-dir">
              {t('import.form.directory')}
            </FieldLabel>
            <Input
              id="repo-adv-dir"
              defaultValue={analysis.build.base_directory ?? ''}
              placeholder="/"
              onChange={(e) => {
                setAdvanced({
                  ...advanced,
                  baseDirectory: e.target.value.trim(),
                })
              }}
            />
          </Field>
          <Field>
            <FieldLabel htmlFor="repo-adv-build">
              {t('import.form.buildType')}
            </FieldLabel>
            <Select
              value={advanced.buildType ?? analysis.build.type}
              onValueChange={(v) => {
                if (v) {
                  setAdvanced({
                    ...advanced,
                    buildType: v as NewAppEdits['buildType'],
                  })
                }
              }}
            >
              <SelectTrigger id="repo-adv-build" className="w-full">
                <SelectValue />
              </SelectTrigger>
              <SelectContent>
                {BUILD_TYPES.map((b) => (
                  <SelectItem key={b} value={b}>
                    {t(`findings.advanced.types.${b}`)}
                  </SelectItem>
                ))}
              </SelectContent>
            </Select>
          </Field>
        </CollapsiblePanel>
      </Collapsible>

      {failure ? (
        <Alert variant="destructive">
          <AlertDescription>{failure}</AlertDescription>
        </Alert>
      ) : null}

      <div className="flex min-w-0 flex-col gap-3 border-t border-border pt-4 sm:flex-row sm:items-center sm:justify-between">
        <p className="min-w-0 text-sm text-muted-foreground" aria-live="polite">
          {t('import.summary', { builder, branch, target })}{' '}
          {t('import.memoryNote', { memory: num(memory) ?? detectedMiB })}{' '}
          {deployOnPush ? t('import.pushOn') : t('import.pushOff')}
        </p>
        <Button type="submit" disabled={deploying} className="w-full sm:w-auto">
          {deploying ? t('import.form.deploying') : t('import.form.deploy')}
        </Button>
      </div>
    </form>
  )
}

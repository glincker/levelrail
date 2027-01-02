import { useRef, useState, type ChangeEvent } from 'react'
import { useTranslation } from 'react-i18next'
import {
  CodeGlassIcon,
  FileCodeGlassIcon,
  FileGlassIcon,
  RefreshCwGlassIcon,
  UploadGlassIcon,
} from '@thesvg/ui-react'
import {
  Card,
  CardContent,
  CardDescription,
  CardHeader,
  CardTitle,
} from '@/components/ui/card'
import { Button } from '@/components/ui/button'
import { Checkbox } from '@/components/ui/checkbox'
import { DialogDescription, DialogTitle } from '@/components/ui/dialog'
import {
  ModalFooter,
  ModalHeader,
  ModalShell,
} from '@/components/ui/modal-shell'
import { Field, FieldDescription, FieldLabel } from '@/components/ui/field'
import { Input } from '@/components/ui/input'
import { Textarea } from '@/components/ui/textarea'
import { PageBanner } from '@/components/PageBanner'
import { LazyInfrastructureDiagram } from '@/components/banners/LazyInfraDiagrams'
import { Tabs, TabsContent, TabsList, TabsTrigger } from '@/components/ui/tabs'
import { IacStudio, type StudioSeed } from '../iac/IacStudio'
import { IacExportButton } from '../IacExportButton'
import { IacTemplateStrip } from '../iac/IacTemplateStrip'
import { IacExportCard } from '../../components/IacExportCard'
import { IacPlanView, IacResultView } from '../../components/IacPlanView'
import { IacIssuesError, useApplyIac, usePlanIac } from '../../queries/iac'
import { useTextFilePick } from '../../hooks/useTextFilePick'
import type { IacFile, IacPlan, IacRequest } from '../../queries/iac'

const pastedName = 'pasted.yaml'

export function InfrastructurePage() {
  const { t } = useTranslation('settingsIac')
  const planIac = usePlanIac()
  const applyIac = useApplyIac()
  const picker = useTextFilePick()

  const [pasted, setPasted] = useState('')
  const [uploaded, setUploaded] = useState<IacFile[]>([])
  const [source, setSource] = useState('')
  const [project, setProject] = useState('')
  const [prune, setPrune] = useState(false)
  const [noDeploy, setNoDeploy] = useState(false)
  const [confirming, setConfirming] = useState(false)
  const [reviewed, setReviewed] = useState<IacPlan | null>(null)
  const uploadRef = useRef<HTMLInputElement>(null)
  const [tab, setTab] = useState('files')
  const [seed, setSeed] = useState<StudioSeed | undefined>()

  const files: IacFile[] = [
    ...uploaded,
    ...(pasted.trim() ? [{ name: pastedName, content: pasted }] : []),
  ]

  function buildRequest(): IacRequest {
    return {
      files,
      source: source.trim() || undefined,
      project: project.trim() || undefined,
      prune: prune || undefined,
      no_deploy: noDeploy || undefined,
    }
  }

  async function handleUpload(e: ChangeEvent<HTMLInputElement>) {
    const picked = Array.from(e.target.files ?? [])
    e.target.value = ''
    const read = await picker.readMany(picked)
    if (read.length > 0) {
      setUploaded(read.map(({ name, text }) => ({ name, content: text })))
    }
  }

  function handlePlan() {
    applyIac.reset()
    setReviewed(null)
    planIac.mutate(buildRequest(), { onSuccess: (plan) => setReviewed(plan) })
  }

  function handleApply() {
    if (!reviewed) return
    setConfirming(false)
    applyIac.mutate({ ...buildRequest(), expected_plan_hash: reviewed.hash })
  }

  const hero = files.length === 0 && !reviewed && !planIac.error
  const size = hero ? 'hero' : 'compact'
  const canPlan = files.length > 0 && !planIac.isPending
  const pruneNeedsSource = prune && !source.trim()
  const pending =
    reviewed !== null &&
    reviewed.summary.create +
      reviewed.summary.update +
      reviewed.summary.delete >
      0
  const canApply =
    pending &&
    reviewed.summary.error === 0 &&
    !applyIac.isPending &&
    !pruneNeedsSource

  return (
    <div className="mx-auto flex w-full min-w-0 max-w-(--glinr-content-max) flex-col gap-(--glinr-page-gap)">
      <input
        ref={uploadRef}
        id="iac-upload"
        type="file"
        multiple
        accept=".yaml,.yml"
        className="sr-only"
        aria-label={t('iacPage.upload')}
        onChange={(e) => void handleUpload(e)}
      />
      <PageBanner
        icon={<FileCodeGlassIcon size="1.4em" />}
        titleKey="settingsIac:iacPage.title"
        descriptionKey={
          hero
            ? 'settingsIac:iacPage.banner.description'
            : 'settingsIac:iacPage.description'
        }
        action={
          <>
            <IacExportButton
              onExported={(text) => {
                setSeed((s) => ({ id: (s?.id ?? 0) + 1, text, exported: true }))
                setTab('studio')
              }}
            />
            <Button
              type="button"
              size="sm"
              variant={hero ? 'default' : 'outline'}
              onClick={() => uploadRef.current?.click()}
            >
              <UploadGlassIcon size="1.4em" aria-hidden="true" />
              {t('iacPage.upload')}
            </Button>
          </>
        }
        illustration={<LazyInfrastructureDiagram size={size} />}
        size={size}
      />

      <Tabs value={tab} onValueChange={setTab}>
        <TabsList>
          <TabsTrigger value="files" icon={<FileGlassIcon size="1.4em" />}>
            {t('iacStudio.tabFiles')}
          </TabsTrigger>
          <TabsTrigger value="studio" icon={<CodeGlassIcon size="1.4em" />}>
            {t('iacStudio.tabStudio')}
          </TabsTrigger>
        </TabsList>
        <TabsContent value="studio">
          <IacStudio seed={seed} />
        </TabsContent>
        <TabsContent
          value="files"
          className="flex flex-col gap-(--glinr-page-gap)"
        >
          {hero ? <IacTemplateStrip onUse={setPasted} /> : null}
          <Card>
            <CardHeader>
              <CardTitle>{t('iacPage.filesTitle')}</CardTitle>
              <CardDescription>{t('iacPage.filesDescription')}</CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <Field>
                <FieldLabel htmlFor="iac-yaml">
                  {t('iacPage.yamlLabel')}
                </FieldLabel>
                <Textarea
                  id="iac-yaml"
                  className="min-h-48 font-mono text-xs"
                  value={pasted}
                  onChange={(e) => setPasted(e.target.value)}
                  placeholder={'version: 1\nkind: App\nmetadata:\n  name: web'}
                />
              </Field>
              <p className="text-xs text-muted-foreground">
                {uploaded.length > 0
                  ? `${t('iacPage.filesChosen', { count: uploaded.length })}: ${uploaded.map((f) => f.name).join(', ')}`
                  : t('iacPage.noFiles')}
              </p>
              {picker.error ? (
                <p role="alert" className="text-sm text-destructive">
                  {picker.error}
                </p>
              ) : null}
              <div className="flex flex-wrap gap-2">
                <Button type="button" disabled={!canPlan} onClick={handlePlan}>
                  {planIac.isPending
                    ? t('iacPage.planning')
                    : t('iacPage.plan')}
                </Button>
                <Button
                  type="button"
                  variant="outline"
                  disabled={!canApply}
                  onClick={() => setConfirming(true)}
                >
                  {t('iacPage.apply')}
                </Button>
              </div>
            </CardContent>
          </Card>

          <Card>
            <CardHeader>
              <CardTitle>{t('iacPage.optionsTitle')}</CardTitle>
              <CardDescription>
                {t('iacPage.optionsDescription')}
              </CardDescription>
            </CardHeader>
            <CardContent className="space-y-4">
              <div className="grid gap-4 sm:grid-cols-2">
                <Field>
                  <FieldLabel htmlFor="iac-source">
                    {t('iacPage.sourceLabel')}
                  </FieldLabel>
                  <Input
                    id="iac-source"
                    value={source}
                    onChange={(e) => setSource(e.target.value)}
                    placeholder={t('iacPage.sourcePlaceholder')}
                  />
                  <FieldDescription>{t('iacPage.sourceHint')}</FieldDescription>
                </Field>
                <Field>
                  <FieldLabel htmlFor="iac-project">
                    {t('iacPage.projectLabel')}
                  </FieldLabel>
                  <Input
                    id="iac-project"
                    value={project}
                    onChange={(e) => setProject(e.target.value)}
                    placeholder={t('iacPage.projectPlaceholder')}
                  />
                </Field>
              </div>
              <div className="space-y-2">
                <label
                  htmlFor="iac-prune"
                  className="flex items-center gap-2 text-sm text-foreground"
                >
                  <Checkbox
                    id="iac-prune"
                    checked={prune}
                    onCheckedChange={(v) => setPrune(v === true)}
                  />
                  {t('iacPage.prune')}
                </label>
                {pruneNeedsSource ? (
                  <p className="text-xs text-tone-warning">
                    {t('iacPage.pruneNeedsSource')}
                  </p>
                ) : null}
                <label
                  htmlFor="iac-no-deploy"
                  className="flex items-center gap-2 text-sm text-foreground"
                >
                  <Checkbox
                    id="iac-no-deploy"
                    checked={noDeploy}
                    onCheckedChange={(v) => setNoDeploy(v === true)}
                  />
                  {t('iacPage.noDeploy')}
                </label>
              </div>
            </CardContent>
          </Card>

          <PlanCard
            planIac={planIac}
            reviewed={reviewed}
            onRetry={handlePlan}
          />
          <ResultCard applyIac={applyIac} onReplan={handlePlan} />
          <IacExportCard />
        </TabsContent>
      </Tabs>

      <ModalShell
        open={confirming}
        onOpenChange={setConfirming}
        size="md"
        focusBody
      >
        <div className="grid gap-4">
          <ModalHeader>
            <DialogTitle>{t('iacPage.confirmTitle')}</DialogTitle>
            <DialogDescription>
              {reviewed
                ? t('iacPage.confirmSummary', {
                    create: reviewed.summary.create,
                    update: reviewed.summary.update,
                    delete: reviewed.summary.delete,
                  })
                : ''}{' '}
              {t('iacPage.confirmNote')}
            </DialogDescription>
          </ModalHeader>
          {reviewed && reviewed.summary.delete > 0 ? (
            <p className="text-sm text-tone-danger">
              {t('iacPage.confirmDeletes', { count: reviewed.summary.delete })}
            </p>
          ) : null}
          <ModalFooter>
            <Button variant="outline" onClick={() => setConfirming(false)}>
              {t('iacPage.cancel')}
            </Button>
            <Button onClick={handleApply}>{t('iacPage.apply')}</Button>
          </ModalFooter>
        </div>
      </ModalShell>
    </div>
  )
}

function PlanCard({
  planIac,
  reviewed,
  onRetry,
}: {
  planIac: ReturnType<typeof usePlanIac>
  reviewed: IacPlan | null
  onRetry: () => void
}) {
  const { t } = useTranslation('settingsIac')
  const error = planIac.error
  if (!error && !reviewed) return null
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('iacPage.planTitle')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {error instanceof IacIssuesError ? (
          <ul className="space-y-1 font-mono text-sm text-tone-danger">
            {error.issues.map((i) => (
              <li key={`${i.file}:${i.line}:${i.message}`}>
                {i.file}:{i.line}: {i.message}
                {i.path ? ` (${i.path})` : ''}
              </li>
            ))}
          </ul>
        ) : error ? (
          <p className="text-sm text-tone-danger">{error.message}</p>
        ) : reviewed ? (
          <IacPlanView plan={reviewed} />
        ) : null}
        {error ? (
          <div className="flex flex-wrap items-center gap-3">
            <Button type="button" size="sm" onClick={onRetry}>
              <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
              {t('iacPage.planAgain')}
            </Button>
            <span className="text-xs text-muted-foreground">
              {t('iacPage.planFailed')}
            </span>
          </div>
        ) : null}
      </CardContent>
    </Card>
  )
}

function ResultCard({
  applyIac,
  onReplan,
}: {
  applyIac: ReturnType<typeof useApplyIac>
  onReplan: () => void
}) {
  const { t } = useTranslation('settingsIac')
  const { data, error } = applyIac
  if (!data && !error) return null
  return (
    <Card>
      <CardHeader>
        <CardTitle>{t('iacPage.resultTitle')}</CardTitle>
      </CardHeader>
      <CardContent className="space-y-3">
        {error ? (
          <p className="text-sm text-tone-danger">{error.message}</p>
        ) : null}
        {error ? (
          <div className="flex flex-wrap items-center gap-3">
            <Button type="button" size="sm" onClick={onReplan}>
              <RefreshCwGlassIcon size="1.4em" aria-hidden="true" />
              {t('iacPage.planAgain')}
            </Button>
            <span className="text-xs text-muted-foreground">
              {t('iacPage.applyFailed')}
            </span>
          </div>
        ) : null}
        {data ? (
          <>
            <IacResultView results={data.results} />
            <p className="text-sm text-muted-foreground">
              {t('iacPage.resultCounts', {
                applied: data.applied,
                failed: data.failed,
                skipped: data.skipped,
              })}
            </p>
          </>
        ) : null}
      </CardContent>
    </Card>
  )
}

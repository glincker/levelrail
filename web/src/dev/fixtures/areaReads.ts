// DEV only: the registry of area fixture files, asked in order before the static reads.
import type { ScenarioData } from './scenarios'
import { NO_FIXTURE, type AreaRead } from './noFixture'
import { systemRead } from './systemFixtures'
import { accessRead } from './accessFixtures'
import { dataRead } from './dataFixtures'
import { opsRead } from './opsFixtures'
import { appFleetRead } from './appFleetFixtures'
import { previewGateRead } from './previewGateFixtures'
import { hubRead } from './hubFixtures'
import { serverTrendRead } from './serverTrendFixtures'
import { nasRead } from './nasFixtures'
import { serverLinksRead } from './serverLinksFixtures'
import { workloadRead } from './workloadReads'

export const AREA_READS: AreaRead[] = [
  systemRead,
  accessRead,
  dataRead,
  opsRead,
  appFleetRead,
  previewGateRead,
  hubRead,
  serverTrendRead,
  nasRead,
  serverLinksRead,
  workloadRead,
]

export function areaRead(data: ScenarioData, url: URL): unknown {
  for (const read of AREA_READS) {
    const body = read(data, url)
    if (body !== NO_FIXTURE) return body
  }
  return NO_FIXTURE
}

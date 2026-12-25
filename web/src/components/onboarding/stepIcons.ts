import {
  BellRingGlassIcon,
  BotGlassIcon,
  CircleCheckGlassIcon,
  DatabaseGlassIcon,
  DownloadGlassIcon,
  GitBranchGlassIcon,
  GlobeGlassIcon,
  KeyGlassIcon,
  LayersGlassIcon,
  MailGlassIcon,
  PaletteGlassIcon,
  PuzzleGlassIcon,
  RefreshCwGlassIcon,
  RocketGlassIcon,
  SearchGlassIcon,
  ServerGlassIcon,
  ShieldCheckGlassIcon,
  SlidersHorizontalGlassIcon,
  SmartphoneGlassIcon,
  SparklesGlassIcon,
  TerminalGlassIcon,
  UserGlassIcon,
  UserPlusGlassIcon,
  type UiIcon,
} from '@thesvg/ui-react'
import type { OnboardingStepId } from './onboardingSteps'

/** The signed-out "create the admin" screen has art too, but is not a step of the flow. */
export type OnboardingArtId = OnboardingStepId | 'account'

export const STEP_ICONS: Record<OnboardingArtId, UiIcon> = {
  account: ShieldCheckGlassIcon,
  intent: LayersGlassIcon,
  profile: UserGlassIcon,
  server: ServerGlassIcon,
  address: GlobeGlassIcon,
  app: RocketGlassIcon,
  live: RocketGlassIcon,
  bring: DownloadGlassIcon,
  tour: SearchGlassIcon,
  extras: SparklesGlassIcon,
  finish: CircleCheckGlassIcon,
  signin: KeyGlassIcon,
  email: MailGlassIcon,
  extensions: PuzzleGlassIcon,
  git: GitBranchGlassIcon,
  twofactor: SmartphoneGlassIcon,
  backups: DatabaseGlassIcon,
  notifications: BellRingGlassIcon,
  updates: RefreshCwGlassIcon,
  invite: UserPlusGlassIcon,
  cli: TerminalGlassIcon,
  agent: BotGlassIcon,
  preferences: PaletteGlassIcon,
  usage: SlidersHorizontalGlassIcon,
}

// ref: 27f09dacf31f

import type { SettingsView } from "../lib/types";

export type DesktopPlatform = "darwin" | "windows" | "linux";

export type SectionProps = {
  s: SettingsView;
  busy: boolean;
  apply: (fn: () => Promise<unknown>, refreshed?: (view: SettingsView | null) => void) => Promise<boolean>;
};

export type ModelsSectionProps = SectionProps & {
  onOpenProviders?: () => void;
  onboarding?: boolean;
  focusProvider?: string;
  focusRequestId?: number;
  onOnboardingComplete?: () => void;
  onOnboardingStart?: () => Promise<void>;
  backgroundApply: (fn: () => Promise<void>) => Promise<void>;
  subtab: "usage" | "access" | "stats";
};

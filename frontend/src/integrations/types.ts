import type { Component } from 'vue';
import type { HelpTopic } from '@/domain/integrations/help';
import type { ConnectionInstance, IntegrationResource, ProviderDefinition } from '@/types/integrations';
export type { IntegrationResource } from '@/types/integrations';
import type { AirQualityReference } from './air-quality/reference';
import type { AlertsReference } from './alerts/reference';
import type { FuelReference } from './fuel/reference';
import type { WasteReference } from './waste/reference';
import type { WeatherReference } from './weather/reference';

/** Installed source contracts are composed here; Home treats their identity as opaque. */
export type IntegrationSourceReference =
  | WasteReference
  | WeatherReference
  | AirQualityReference
  | AlertsReference
  | FuelReference;

/** A capability-owned icon component and its presentation-only inputs. */
export interface SourceIcon {
  component: Component;
  props: Record<string, unknown>;
}
/** One source summary row; values and icons belong to the capability presenter. */
export interface SourceRow {
  id: string;
  title: string;
  value: string;
  colour: string | null;
  icon?: SourceIcon;
}
/** Semantic accent token names a compact Home tile may use; mapped to theme variables by the UI. */
export type IntegrationTileAccent =
  | 'misc'
  | 'info'
  | 'air'
  | 'energy'
  | 'power'
  | 'temp'
  | 'humidity'
  | 'light'
  | 'ok'
  | 'warn';

/** Short state chip shown in a compact tile header; text is always present, never colour alone. */
export interface IntegrationTileTag {
  label: string;
  tone?: 'neutral' | 'ok' | 'warn' | 'info' | 'accent';
}

/**
 * Capability-owned compact Home tile view model. Home renders labels and values only — no prose,
 * origin paragraph or status sentence. Full details stay in the integration result opened by click;
 * missing values use the shared missing placeholder rather than a guessed zero.
 */
export interface IntegrationTilePresentation {
  /** Header label, rendered uppercase by the Quiet Grid tile. */
  label: string;
  /** Main value shown at the device-tile scale. */
  value: string;
  /** Optional unit or short qualifier immediately after the value. */
  unit?: string;
  /** Optional short secondary phrase beside the value (for example a condition or bin name). */
  note?: string;
  /** Optional semantic chip in the header. */
  tag?: IntegrationTileTag;
  /** Optional single short footer fact (never a sentence or description). */
  foot?: string;
  /** Optional semantic accent shared by the tile icon and subtle background tint. */
  accent?: IntegrationTileAccent;
  /** Optional warning treatment; source warning/error state still adds the standard cue. */
  tone?: 'neutral' | 'warn';
}
/** Shared Home/Panel view model; it owns neither transport nor saved placement. */
export interface IntegrationSourcePresentation {
  pickerLabel?: string;
  selectable?: boolean;
  detail?: string;
  icon?: SourceIcon;
  reference: IntegrationSourceReference;
  title: string;
  value: string;
  origin: string;
  status: string;
  checked: string;
  colour: string | null;
  warning: boolean;
  error?: boolean;
  rows: SourceRow[];
  /** Compact Home tile view model; omitted only for tests/legacy callers, never for built-ins. */
  tile?: IntegrationTilePresentation;
}
/** Domain presentation boundary consumed by generic Home and Connections components. */
export interface IntegrationSourceKind {
  title: string;
  requiresService: boolean;
}
export interface IntegrationPresenter {
  setup(provider: ProviderDefinition): IntegrationSetupPresentation;
  contractVersion: string;
  integrationType: string;
  /** Optional capability-owned guidance appended to the shared integration help. */
  help?(providerId: string): readonly HelpTopic[];
  widget(instance: ConnectionInstance): IntegrationWidget;
  sourceKinds: Record<string, IntegrationSourceKind>;
  sources(instance: ConnectionInstance, resource: IntegrationResource): IntegrationSourcePresentation[];
  icon(kind: string, colour: string | null): SourceIcon;
  results: Component;
}

/** Compact connection presentation supplied by a capability, with opaque icons. */
export interface IntegrationWidgetRow {
  id: string;
  name: string;
  colour: string | null;
  nextDateISO: string | null;
  date: string;
  icon?: SourceIcon;
}
export interface IntegrationWidget {
  rows: IntegrationWidgetRow[];
  remaining: number;
  remainingLabel: string;
  status: string;
  checked: string | null;
  icon?: SourceIcon;
  /**
   * Where the board entry should lead, when it should not lead to the integration page.
   *
   * A provider that is read continuously has its own live surface, and the integration page is only
   * a summary of it. Without this the operator had to open the summary, then click through to the
   * thing they actually wanted — two navigations to reach the obvious destination.
   *
   * `label` names that surface in the accessible name ("Open Enrolled sensors radar"), so this file
   * stays free of any one capability's vocabulary.
   */
  destination?: { name: string; label: string };
}

/** One external service used by Setup, shown as a named link rather than a raw URL. */
export interface SetupServiceLink {
  label: string;
  url: string;
}

/** Capability-owned setup copy and input hints consumed by the generic wizard. */
export interface IntegrationSetupPresentation {
  title: string;
  sectionTitle: string;
  defaultName: string;
  searchLabel: string;
  searchPlaceholder?: string;
  searchButton: string;
  noResults?: string;
  choiceLabel: string;
  choicePlaceholder: string;
  searchMaxLength: number;
  autocomplete: string;
  notice: string;
  keyURL?: string;
  providerURL?: string;
  services?: SetupServiceLink[];
}

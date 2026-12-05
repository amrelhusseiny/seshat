import type { ComponentType } from "react";
import AccessTokenSection from "./AccessTokenSection";
import ConfigurationSection from "./ConfigurationSection";
import EditorSection from "./EditorSection";
import InstanceSection from "./InstanceSection";
import MemoExportSection from "./MemoExportSection";
import MyAccountSection from "./MyAccountSection";
import PreferencesSection from "./PreferencesSection";
import ResourceStatsSection from "./ResourceStatsSection";
import StorageSection from "./StorageSection";
import type { SettingSectionKey } from "./settingSections";
import TagsSection from "./TagsSection";
import WebhookSection from "./WebhookSection";

/**
 * The section bodies, kept apart from the section list so the sidebar can name
 * every section without downloading the settings pages it does not open.
 */
export const SETTING_SECTION_COMPONENTS: Record<SettingSectionKey, ComponentType> = {
  "my-account": MyAccountSection,
  "memo-export": MemoExportSection,
  "access-token": AccessTokenSection,
  preference: PreferencesSection,
  editor: EditorSection,
  webhook: WebhookSection,
  system: InstanceSection,
  storage: StorageSection,
  tags: TagsSection,
  "resource-stats": ResourceStatsSection,
  configuration: ConfigurationSection,
};

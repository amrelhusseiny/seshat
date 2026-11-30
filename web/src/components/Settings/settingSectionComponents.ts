import type { ComponentType } from "react";
import AccessTokenSection from "./AccessTokenSection";
import ConfigurationSection from "./ConfigurationSection";
import EditorSection from "./EditorSection";
import InstanceSection from "./InstanceSection";
import MemberSection from "./MemberSection";
import MemoExportSection from "./MemoExportSection";
import MyAccountSection from "./MyAccountSection";
import NotificationSection from "./NotificationSection";
import PreferencesSection from "./PreferencesSection";
import ResourceStatsSection from "./ResourceStatsSection";
import SpacesSection from "./SpacesSection";
import SSOSection from "./SSOSection";
import StorageSection from "./StorageSection";
import type { SettingSectionKey } from "./settingSections";
import TagsSection from "./TagsSection";
import UsageLimitsSection from "./UsageLimitsSection";
import WebhookSection from "./WebhookSection";

/**
 * The section bodies, kept apart from the section list so the sidebar can name
 * every section without downloading the settings pages it does not open.
 */
export const SETTING_SECTION_COMPONENTS: Record<SettingSectionKey, ComponentType> = {
  "my-account": MyAccountSection,
  "memo-export": MemoExportSection,
  spaces: SpacesSection,
  "access-token": AccessTokenSection,
  preference: PreferencesSection,
  editor: EditorSection,
  webhook: WebhookSection,
  member: MemberSection,
  system: InstanceSection,
  tags: TagsSection,
  storage: StorageSection,
  "usage-limits": UsageLimitsSection,
  notification: NotificationSection,
  sso: SSOSection,
  "resource-stats": ResourceStatsSection,
  configuration: ConfigurationSection,
};

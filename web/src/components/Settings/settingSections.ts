import {
  ArrowLeftRightIcon,
  AstroidIcon,
  BarChart3Icon,
  CogIcon,
  DatabaseIcon,
  FileCogIcon,
  GaugeIcon,
  KeyIcon,
  KeyRoundIcon,
  type LucideIcon,
  MailIcon,
  Settings2Icon,
  SquarePenIcon,
  TagsIcon,
  UserIcon,
  UsersIcon,
  WebhookIcon,
} from "lucide-react";
import { InstanceSetting_Key } from "@/types/proto/api/instance_service_pb";

export type SettingSectionKey =
  | "my-account"
  | "memo-export"
  | "spaces"
  | "access-token"
  | "preference"
  | "editor"
  | "webhook"
  | "member"
  | "system"
  | "storage"
  | "usage-limits"
  | "notification"
  | "sso"
  | "tags"
  | "resource-stats"
  | "configuration";

type SettingSectionScope = "basic" | "admin";

export interface SettingSectionDefinition {
  key: SettingSectionKey;
  scope: SettingSectionScope;
  labelKey: `setting.${SettingSectionKey}.label`;
  icon: LucideIcon;
  preloadSettingKeys?: InstanceSetting_Key[];
}

export const SETTINGS_SECTIONS: SettingSectionDefinition[] = [
  {
    key: "my-account",
    scope: "basic",
    labelKey: "setting.my-account.label",
    icon: UserIcon,
  },
  {
    key: "spaces",
    scope: "basic",
    labelKey: "setting.spaces.label",
    icon: AstroidIcon,
  },
  {
    key: "access-token",
    scope: "basic",
    labelKey: "setting.access-token.label",
    icon: KeyRoundIcon,
  },
  {
    key: "preference",
    scope: "basic",
    labelKey: "setting.preference.label",
    icon: CogIcon,
  },
  {
    key: "editor",
    scope: "basic",
    labelKey: "setting.editor.label",
    icon: SquarePenIcon,
  },
  {
    key: "webhook",
    scope: "basic",
    labelKey: "setting.webhook.label",
    icon: WebhookIcon,
  },
  {
    key: "member",
    scope: "admin",
    labelKey: "setting.member.label",
    icon: UsersIcon,
  },
  {
    key: "system",
    scope: "admin",
    labelKey: "setting.system.label",
    icon: Settings2Icon,
  },
  {
    key: "tags",
    scope: "basic",
    labelKey: "setting.tags.label",
    icon: TagsIcon,
  },
  {
    key: "memo-export",
    scope: "basic",
    labelKey: "setting.memo-export.label",
    icon: ArrowLeftRightIcon,
  },
  {
    key: "storage",
    scope: "admin",
    labelKey: "setting.storage.label",
    icon: DatabaseIcon,
    preloadSettingKeys: [InstanceSetting_Key.STORAGE],
  },
  {
    key: "usage-limits",
    scope: "admin",
    labelKey: "setting.usage-limits.label",
    icon: GaugeIcon,
  },
  {
    key: "notification",
    scope: "admin",
    labelKey: "setting.notification.label",
    icon: MailIcon,
    preloadSettingKeys: [InstanceSetting_Key.NOTIFICATION],
  },
  {
    key: "sso",
    scope: "admin",
    labelKey: "setting.sso.label",
    icon: KeyIcon,
  },
  {
    key: "resource-stats",
    scope: "admin",
    labelKey: "setting.resource-stats.label",
    icon: BarChart3Icon,
  },
  {
    key: "configuration",
    scope: "admin",
    labelKey: "setting.configuration.label",
    icon: FileCogIcon,
  },
];

export const DEFAULT_SETTING_SECTION: SettingSectionKey = "my-account";

export const isSettingSectionKey = (value: string): value is SettingSectionKey => {
  return SETTINGS_SECTIONS.some((section) => section.key === value);
};

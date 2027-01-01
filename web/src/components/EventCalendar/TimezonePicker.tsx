import { Combobox } from "@usememos/ui";
import { GlobeIcon } from "lucide-react";
import { useCallback, useMemo } from "react";
import { useTranslate } from "@/utils/i18n";
import { timeZoneMatchesSearch, timeZoneOptions } from "./timezones";

interface Props {
  value: string;
  onChange: (value: string) => void;
  className?: string;
}

/** Picks an IANA time zone, filtering as the name is typed. */
const TimezonePicker = ({ value, onChange, className }: Props) => {
  const t = useTranslate();
  const label = t("calendar-events.field-timezone");
  const options = useMemo(() => timeZoneOptions(value), [value]);
  const filter = useCallback((zone: string, query: string) => timeZoneMatchesSearch(zone, query), []);

  return (
    <Combobox.Root
      items={options}
      value={value}
      onValueChange={(next) => next && onChange(next as string)}
      itemToStringLabel={(zone) => zone}
      filter={filter}
    >
      <Combobox.Input
        icon={<GlobeIcon />}
        aria-label={label}
        triggerLabel={label}
        placeholder={`${t("common.search")} ${label.toLowerCase()}`}
        className={className}
      />
      <Combobox.Popup>
        <Combobox.Empty>{t("calendar-events.timezone-empty")}</Combobox.Empty>
        <Combobox.List aria-label={label}>
          {(zone: string) => (
            <Combobox.Item key={zone} value={zone}>
              {zone}
            </Combobox.Item>
          )}
        </Combobox.List>
      </Combobox.Popup>
    </Combobox.Root>
  );
};

export default TimezonePicker;

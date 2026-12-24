import { useState } from "react";
import { Field, Select, cn, inputCls } from "./ui";
import { useT } from "../lib/i18n";

/**
 * Mainstream client User-Agents offered in the picker. Keep in sync with
 * KnownUserAgents in internal/subscription/ua.go.
 */
export const USER_AGENT_PRESETS: { label: string; value: string }[] = [
  { label: "Shadowrocket", value: "Shadowrocket/2110" },
  { label: "Clash Verge", value: "clash-verge/v1.7.7" },
  { label: "Clash Meta for Android", value: "ClashMetaForAndroid/2.11.6.Meta" },
  { label: "ClashX Meta", value: "ClashX Meta/1.4.2" },
  { label: "Clash", value: "Clash/1.9.0" },
  { label: "Stash", value: "Stash/2.7.0 Clash/1.9.0" },
  { label: "Clash for Windows", value: "Clash for Windows/0.20.39" },
  { label: "v2rayN", value: "v2rayN/6.0" },
  { label: "sing-box", value: "sing-box/1.9.0" },
];

const AUTO = "__auto__";
const CUSTOM = "__custom__";

type Mode = string;

function modeOf(value: string): Mode {
  const v = (value ?? "").trim();
  if (!v || v.toLowerCase() === "auto") return AUTO;
  return USER_AGENT_PRESETS.some((p) => p.value === v) ? v : CUSTOM;
}

export function UserAgentField({
  value,
  onChange,
  label,
}: {
  value: string;
  onChange: (value: string) => void;
  label?: string;
}) {
  const { t } = useT();
  const [mode, setMode] = useState<Mode>(() => modeOf(value));
  const isAuto = mode === AUTO;

  return (
    <div className="min-w-0">
      <Field
        label={label ?? t("User-Agent")}
        hint={isAuto ? t("自动依次尝试常见客户端 User-Agent，成功后固定使用成功的那个。") : undefined}
      >
        <Select
          className="w-full"
          value={mode}
          onChange={(e) => {
            const next = e.target.value;
            setMode(next);
            if (next === AUTO) onChange("");
            else if (next === CUSTOM) onChange("");
            else onChange(next);
          }}
          aria-label={label ?? t("User-Agent")}
        >
          <option value={AUTO}>{t("自动选择（推荐）")}</option>
          {USER_AGENT_PRESETS.map((p) => (
            <option key={p.value} value={p.value}>
              {p.label}
            </option>
          ))}
          <option value={CUSTOM}>{t("自定义…")}</option>
        </Select>
      </Field>
      {mode === CUSTOM && (
        <input
          value={value}
          onChange={(e) => onChange(e.target.value)}
          placeholder={t("手动填写 User-Agent")}
          className={cn(inputCls, "mt-2 font-mono text-[12px]")}
        />
      )}
    </div>
  );
}

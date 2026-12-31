import { useEffect, useState } from "react";
import { RuleSetService } from "../mygo";

export type RuleSetNames = Record<string, string>;

let cached: RuleSetNames | null = null;

export async function loadRuleSetNames(force = false): Promise<RuleSetNames> {
  if (cached && !force) return cached;
  try {
    const list = await RuleSetService.list();
    const names: RuleSetNames = {};
    for (const rs of list) names[rs.id] = rs.name;
    cached = names;
    return names;
  } catch {
    return cached ?? {};
  }
}

/** Returns rule set ID → display name, refreshed on mount. */
export function useRuleSetNames(): RuleSetNames {
  const [names, setNames] = useState<RuleSetNames>(() => cached ?? {});
  useEffect(() => {
    let alive = true;
    void loadRuleSetNames().then((next) => {
      if (alive) setNames(next);
    });
    return () => {
      alive = false;
    };
  }, []);
  return names;
}

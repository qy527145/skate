import { useEffect, useState } from "react";
import { RuleSetService, type RuleSet } from "../mygo";

export type RuleSetNames = Record<string, string>;

let cachedNames: RuleSetNames | null = null;
let cachedList: RuleSet[] | null = null;
let pending: Promise<RuleSetNames> | null = null;

export async function loadRuleSetNames(force = false): Promise<RuleSetNames> {
  if (cachedNames && !force) return cachedNames;
  if (pending && !force) return pending;
  pending = (async () => {
    try {
      const list = await RuleSetService.list();
      const names: RuleSetNames = {};
      for (const rs of list) names[rs.id] = rs.name;
      cachedList = list;
      cachedNames = names;
      return names;
    } catch {
      return cachedNames ?? {};
    } finally {
      pending = null;
    }
  })();
  return pending;
}

/** Returns rule set ID → display name, refreshed on mount. */
export function useRuleSetNames(): RuleSetNames {
  const [names, setNames] = useState<RuleSetNames>(() => cachedNames ?? {});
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

/** Returns the cached rule set metadata list (null until first load finishes). */
export function useRuleSetList(): RuleSet[] | null {
  const [list, setList] = useState<RuleSet[] | null>(() => cachedList);
  useEffect(() => {
    if (cachedList) {
      setList(cachedList);
      return;
    }
    let alive = true;
    void loadRuleSetNames().then(() => {
      if (alive) setList(cachedList);
    });
    return () => {
      alive = false;
    };
  }, []);
  return list;
}

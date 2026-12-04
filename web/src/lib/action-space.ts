// 动作空间的前端视图模型。
//
// 唯一真源是 Go 侧 orchestrator/internal/action 的 specs 表（经
// GET /api/sapper/actions 暴露）；这里不再保存 kind 清单副本，
// 只负责把后端返回的 Spec 列表分组计数，避免前后端两套字典漂移。
export type ActionSpec = {
  kind: string;
  group: string;
  executor: string;
  mutating: boolean;
  alias_of?: string;
};

/**
 * GET /api/sapper/actions 附带的覆盖度：已接 have 条 / 共 total 条，
 * uncovered 是跑到会明确报错的 Kind。
 *
 * 数字来自 Go 侧 Registry.Coverage()/Uncovered()，前端只负责展示；
 * 这里刻意不提供「自己按 executor 字段推一遍」的函数 —— 推出来的第二个
 * 数字迟早会和后端打架。
 */
export type ActionCoverage = {
  have: number;
  total: number;
  uncovered: string[];
};

/** 未接动作集合。coverage 缺失时返回空集，面板按「全部已接」之前先显示 —。 */
export function uncoveredSet(coverage: ActionCoverage | undefined): ReadonlySet<string> {
  return new Set(coverage?.uncovered ?? []);
}

/** 覆盖率数字。total<=0 时返回 null，避免把「接口没给」画成 0/0。 */
export function coverageNumbers(coverage: ActionCoverage | undefined): { have: number; total: number } | null {
  if (!coverage || coverage.total <= 0) return null;
  return { have: coverage.have, total: coverage.total };
}

export const ACTION_GROUPS = ["recon", "scan", "verify", "mutate", "post", "meta"] as const;
export type ActionGroup = (typeof ACTION_GROUPS)[number];

export function isActionGroup(value: string): value is ActionGroup {
  return (ACTION_GROUPS as readonly string[]).includes(value);
}

export function actionGroupCounts(items: readonly ActionSpec[]) {
  return ACTION_GROUPS.map((group) => ({
    group,
    count: items.filter((item) => item.group === group).length,
    mutating: items.filter((item) => item.group === group && item.mutating).length,
  }));
}

/** 兼容旧名的动作不计入正式动作数（后端 AliasOf 非空即为兼容项）。 */
export function canonicalActionCount(items: readonly ActionSpec[]) {
  return items.filter((item) => !item.alias_of).length;
}

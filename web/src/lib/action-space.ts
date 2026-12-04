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

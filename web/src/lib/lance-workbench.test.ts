import { describe, expect, it } from "vitest";

import { parseTaskSnapshot } from "@/lib/lance-workbench";

describe("parseTaskSnapshot", () => {
  it("reads the report counts, warning, and record statuses from the report contract", () => {
    const snapshot = parseTaskSnapshot(`# Lance 任务核对单

- 本页记录：3
- 有材料待核：1
- 待补材料：1
- 记录不可读：1

> 本页是探索图记录快照，不是验证闸门结论。

## 图记录

- 节点 #18：有材料待核
- 节点 #19：记录不可读
- 节点 #20：待补材料
`);

    expect(snapshot.title).toBe("Lance 任务核对单");
    expect(snapshot.counts).toEqual({ records: 3, withMaterial: 1, needsMaterial: 1, unreadable: 1 });
    expect(snapshot.records).toEqual([
      { id: "18", status: "有材料待核" },
      { id: "19", status: "记录不可读" },
      { id: "20", status: "待补材料" },
    ]);
    expect(snapshot.warning).toContain("未经过验证闸门过滤");
  });
});

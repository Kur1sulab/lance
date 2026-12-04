"use client";

import * as React from "react";

import { cn } from "@/lib/utils";

/**
 * 品牌翅膀（Wing 设计语言 §1 / §1.1）。
 *
 * 两个渲染档位：
 * - `full`：≥320px 的首屏/空态/报告封面。三层同一张蚀刻图，蓝本体 + 绿/红
 *   套色偏移；容器按 1008.72 / 433.61 撑开，禁止写死 height。
 * - `mark`（默认）：96–300px 的顶栏/侧栏/登录位。单色剪影，只有一层，
 *   不加套色、不加 dodge —— 网点纹理在小尺寸会糊成彩色噪点。
 *
 * 颜色一律取 token（`--wing-blue`），组件本身不写色值；图形由 CSS mask
 * 取 /wing.svg 的亮度。每屏至多一处。
 */
type WingVariant = "mark" | "full";

type WingProps = Omit<React.ComponentProps<"div">, "children"> & {
  variant?: WingVariant;
};

function Wing({ variant = "mark", className, ...props }: WingProps) {
  const isFull = variant === "full";
  return (
    <div
      aria-hidden="true"
      data-slot="wing"
      data-variant={variant}
      className={cn("wing", isFull ? "wing--full" : "wing--mark", className)}
      {...props}
    >
      {isFull ? (
        <>
          <i />
          <i />
          <i />
        </>
      ) : null}
    </div>
  );
}

export { Wing };
export type { WingProps, WingVariant };

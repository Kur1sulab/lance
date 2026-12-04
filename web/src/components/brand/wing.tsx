"use client";

import * as React from "react";

import { cn } from "@/lib/utils";

/**
 * 品牌翅膀（Wing 设计语言 §1）。
 *
 * 三层同一张蚀刻图：底层蓝本体，绿/红为套色偏移层。图形由 CSS mask 取
 * /wing.svg 的亮度，颜色永远来自 token，所以任何主题下形状不变、只换色。
 * 每屏至多一次；尺寸 < 96px 时网点会糊，别当图标用。
 */
function Wing({ className, ...props }: React.ComponentProps<"div">) {
  return (
    <div aria-hidden="true" data-slot="wing" className={cn("wing", className)} {...props}>
      <i />
      <i />
      <i />
    </div>
  );
}

export { Wing };

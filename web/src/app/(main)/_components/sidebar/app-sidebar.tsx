"use client";

import Link from "next/link";

import { useShallow } from "zustand/react/shallow";

import { Wing } from "@/components/brand/wing";
import {
  Sidebar,
  SidebarContent,
  SidebarFooter,
  SidebarHeader,
  useSidebar,
} from "@/components/ui/sidebar";
import { APP_CONFIG } from "@/config/app-config";
import { useCurrentUser } from "@/hooks/use-current-user";
import { LANDING_PATH } from "@/navigation/landing";
import { visibleSidebarItems } from "@/navigation/sidebar/sidebar-items";
import { usePreferencesStore } from "@/stores/preferences/preferences-provider";

import { NavMain } from "./nav-main";
import { NavUser } from "./nav-user";
import { SidebarSupportCard } from "./sidebar-support-card";

// 品牌位：翅膀只在这里出现一次，用 Mark 档（单色剪影 / 120px，Wing §1.1）。
// 收起成图标轨时整块收掉 —— 不留半个标志，也不留一个带内边距的空盒子。
function SidebarBrand() {
  const { state, isMobile } = useSidebar();
  if (state === "collapsed" && !isMobile) return null;
  return (
    <Link
      prefetch={false}
      href={LANDING_PATH}
      className="flex flex-col gap-3 px-2 pt-2 pb-3 outline-hidden"
    >
      <Wing variant="mark" className="wing--brand" />
      <div className="min-w-0">
        <div className="wordmark text-[15px] text-foreground">{APP_CONFIG.name}</div>
        <div className="stat mt-1.5 text-[10px] tracking-[.14em] text-muted-foreground uppercase">
          v{APP_CONFIG.version}
        </div>
      </div>
    </Link>
  );
}

// 品牌位的容器本身也跟着收掉：SidebarHeader 自带 p-2，留着就是一块 16px 的空盒子。
function SidebarBrandHeader() {
  const { state, isMobile } = useSidebar();
  if (state === "collapsed" && !isMobile) return null;
  return (
    <SidebarHeader className="p-2">
      <SidebarBrand />
    </SidebarHeader>
  );
}

export function AppSidebar({ ...props }: React.ComponentProps<typeof Sidebar>) {
  const currentUser = useCurrentUser();
  const { sidebarVariant, sidebarCollapsible, isSynced } = usePreferencesStore(
    useShallow((s) => ({
      sidebarVariant: s.sidebarVariant,
      sidebarCollapsible: s.sidebarCollapsible,
      isSynced: s.isSynced,
    })),
  );

  const variant = isSynced ? sidebarVariant : props.variant;
  const collapsible = isSynced ? sidebarCollapsible : props.collapsible;

  return (
    <Sidebar {...props} variant={variant} collapsible={collapsible}>
      <SidebarBrandHeader />
      <SidebarContent>
        <NavMain items={visibleSidebarItems} />
        {/* <NavDocuments items={data.documents} /> */}
        {/* <NavSecondary items={data.navSecondary} className="mt-auto" /> */}
      </SidebarContent>
      <SidebarFooter>
        <NavUser user={currentUser} />
      </SidebarFooter>
    </Sidebar>
  );
}

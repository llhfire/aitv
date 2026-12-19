import {
    Clapperboard,
    ClipboardList,
    Coins,
    Film,
    Images,
    Megaphone,
    PanelsTopLeft,
    Plus,
    ShieldCheck,
    ShoppingBag,
    Sparkles,
    Wrench,
    type LucideIcon,
} from "lucide-react";

import { navigationTools, type NavigationToolSlug } from "@/constant/navigation-tools";
import { isCreativePreviewMode } from "@/services/workspace-mode";

export type WorkspaceNavItem = {
    id: string;
    title: string;
    icon?: LucideIcon;
    to?: string;
    shortcut?: string;
    badge?: string | number;
    disabled?: boolean;
    action?: "search";
    children?: WorkspaceNavItem[];
};

export type WorkspaceNavGroup = {
    heading?: string;
    items: WorkspaceNavItem[];
};

function toolItem(slug: NavigationToolSlug, to: string): WorkspaceNavItem {
    const tool = navigationTools.find((item) => item.slug === slug);
    return { id: slug, title: tool?.label ?? slug, icon: tool?.icon, to };
}

export function buildWorkspaceNavGroups(
    features: { pluginCenterEnabled?: boolean },
    isAdmin: boolean,
    role?: string,
): { groups: WorkspaceNavGroup[] } {
    if (isCreativePreviewMode() && role === "promoter") {
        return {
            groups: [
                {
                    heading: "推广工作台",
                    items: [
                        { id: "promoter", title: "我的推广商品", icon: Megaphone, to: "/promoter" },
                        { id: "credits", title: "积分流水", icon: Coins, to: "/credits" },
                    ],
                },
            ],
        };
    }
    if (isCreativePreviewMode()) {
        return {
            groups: [
                {
                    items: [{ ...toolItem("canvas", "/canvas"), title: "画布" }],
                },
                {
                    heading: "一键创作",
                    items: [
                        { id: "studio-commerce", title: "带货项目", icon: ShoppingBag, to: "/studio/commerce" },
                        { id: "studio-marketing", title: "产品口播广告", icon: PanelsTopLeft, to: "/studio/marketing" },
                        { id: "studio-drama", title: "短剧创作", icon: Film, to: "/studio/drama" },
                        { id: "studio-skit", title: "搞笑带货小剧场", icon: Sparkles, to: "/studio/skit" },
                        { id: "studio-reference", title: "参考广告创作", icon: Clapperboard, to: "/studio/reference" },
                        { id: "studio-tools", title: "创作工具箱", icon: Wrench, to: "/studio/tools" },
                    ],
                },
                {
                    heading: "资产与管理",
                    items: [
                        { id: "library", title: "素材库", icon: Images, to: "/library" },
                        { id: "tasks", title: "任务中心", icon: ClipboardList, to: "/tasks" },
                        { id: "credits", title: "积分流水", icon: Coins, to: "/credits" },
                        ...(isAdmin ? [{ id: "admin", title: "运营后台", icon: ShieldCheck, to: "/admin" }] : []),
                    ],
                },
            ],
        };
    }
    const extensionItems: WorkspaceNavItem[] = [
        { ...toolItem("skills", "/skills"), title: "技能" },
        ...(features.pluginCenterEnabled ? [{ ...toolItem("plugins", "/plugins"), title: "插件" }] : []),
    ];

    const groups: WorkspaceNavGroup[] = [
        {
            items: [{ id: "new", title: "开始创作", icon: Plus, to: "/" }],
        },
        {
            items: [
                { ...toolItem("canvas", "/project"), title: "项目" },
                { ...toolItem("assets", "/assets"), title: "资产" },
            ],
        },
        {
            heading: "扩展",
            items: extensionItems,
        },
    ];

    return { groups };
}

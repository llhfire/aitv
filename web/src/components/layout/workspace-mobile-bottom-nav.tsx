import { Clapperboard, ClipboardList, Menu, PanelsTopLeft, ShoppingBag } from "lucide-react";
import { Link, useLocation } from "react-router";

import { cn } from "@/lib/utils";

const MOBILE_QUICK_NAV = [
    { id: "canvas", title: "画布", to: "/canvas", icon: PanelsTopLeft },
    { id: "commerce", title: "带货", to: "/studio/commerce", icon: ShoppingBag },
    { id: "reference", title: "参考", to: "/studio/reference", icon: Clapperboard },
    { id: "tasks", title: "任务", to: "/tasks", icon: ClipboardList },
] as const;

export function WorkspaceMobileBottomNav({
    onOpenMore,
    moreExpanded,
}: {
    onOpenMore: () => void;
    moreExpanded: boolean;
}) {
    const { pathname } = useLocation();
    const matches = (to: string) => pathname === to || pathname.startsWith(`${to}/`);
    const anyQuickActive = MOBILE_QUICK_NAV.some((item) => matches(item.to));

    return (
        <nav className="app-workspace-mobile-bottom-nav" aria-label="移动端快捷导航">
            {MOBILE_QUICK_NAV.map((item) => {
                const active = matches(item.to);
                const Icon = item.icon;
                return (
                    <Link
                        key={item.id}
                        to={item.to}
                        aria-current={active ? "page" : undefined}
                        data-state={active ? "active" : "idle"}
                        className={cn("app-workspace-mobile-nav-item", active && "is-active")}
                    >
                        <Icon className="size-[18px]" strokeWidth={1.8} aria-hidden />
                        <span>{item.title}</span>
                    </Link>
                );
            })}
            <button
                type="button"
                onClick={onOpenMore}
                aria-expanded={moreExpanded}
                aria-controls="app-workspace-sidebar"
                data-state={!anyQuickActive ? "active" : "idle"}
                className={cn("app-workspace-mobile-nav-item", !anyQuickActive && "is-active")}
            >
                <Menu className="size-[18px]" strokeWidth={1.8} aria-hidden />
                <span>更多</span>
            </button>
        </nav>
    );
}

import {
    Activity,
    ArrowLeft,
    BarChart3,
    Building2,
    Cpu,
    ScrollText,
    ShieldCheck,
    Tags,
    Users,
    type LucideIcon,
} from "lucide-react";
import { Link, NavLink, Outlet } from "react-router";

import { cn } from "@/lib/utils";
import { useUserStore } from "@/stores/use-user-store";

import { AdminForbidden } from "./admin-shared";

export type AdminNavItem = {
    to: string;
    label: string;
    icon: LucideIcon;
};

export const ADMIN_NAV_ITEMS: AdminNavItem[] = [
    { to: "/admin/analytics", label: "数据分析", icon: BarChart3 },
    { to: "/admin/users", label: "用户管理", icon: Users },
    { to: "/admin/orgs", label: "企业与邀请码", icon: Building2 },
    { to: "/admin/pricing", label: "定价管理", icon: Tags },
    { to: "/admin/tasks", label: "任务监控", icon: Activity },
    { to: "/admin/models", label: "模型配置", icon: Cpu },
    { to: "/admin/audits", label: "审计日志", icon: ScrollText },
];

export default function AdminLayout() {
    const user = useUserStore((state) => state.user);
    return <AdminConsoleShell isAdmin={user?.role === "admin"} />;
}

/** 运营后台壳层：访问控制 + 固定 228px 侧栏 + 唯一主滚动区。 */
export function AdminConsoleShell({ isAdmin }: { isAdmin: boolean }) {
    if (!isAdmin) {
        return (
            <div className="app-user-workspace flex min-h-dvh min-w-0 flex-col bg-background text-foreground">
                <AdminForbidden />
            </div>
        );
    }

    return (
        <div
            data-admin-console
            className="app-user-workspace app-product-workspace flex h-dvh min-h-0 min-w-0 overflow-hidden bg-background text-foreground"
        >
            <aside className="flex w-[228px] shrink-0 flex-col overflow-hidden border-r border-border bg-surface">
                <div className="flex min-h-16 items-center gap-2.5 border-b border-border px-4">
                    <span className="flex size-9 shrink-0 items-center justify-center rounded-lg bg-surface-secondary text-foreground">
                        <ShieldCheck className="size-5" aria-hidden />
                    </span>
                    <div className="min-w-0">
                        <p className="truncate text-[var(--fs-heading)] font-semibold leading-6 text-foreground">运营管理后台</p>
                        <p className="truncate text-[var(--fs-caption)] leading-[18px] text-muted-foreground">BeefTV 运营控制台</p>
                    </div>
                </div>
                <nav aria-label="运营后台主导航" className="flex min-h-0 flex-1 flex-col gap-1 px-2 py-3">
                    {ADMIN_NAV_ITEMS.map((item) => {
                        const Icon = item.icon;
                        return (
                            <NavLink
                                key={item.to}
                                to={item.to}
                                className={({ isActive }) =>
                                    cn(
                                        "flex min-h-10 items-center gap-2.5 rounded-lg px-3 text-[var(--fs-body)] leading-[22px] transition-colors focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring",
                                        isActive
                                            ? "bg-surface-secondary font-medium text-foreground"
                                            : "text-muted-foreground hover:bg-surface-hover hover:text-foreground",
                                    )
                                }
                            >
                                {({ isActive }) => (
                                    <>
                                        <Icon className="size-4 shrink-0" aria-hidden />
                                        <span className="truncate">{item.label}</span>
                                        {isActive ? <span aria-hidden className="ml-auto size-1.5 shrink-0 rounded-full bg-foreground" /> : null}
                                    </>
                                )}
                            </NavLink>
                        );
                    })}
                </nav>
                <div className="border-t border-border p-2">
                    <Link
                        to="/canvas"
                        className="flex min-h-10 items-center gap-2.5 rounded-lg px-3 text-[var(--fs-body)] leading-[22px] text-muted-foreground transition-colors hover:bg-surface-hover hover:text-foreground focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-ring"
                    >
                        <ArrowLeft className="size-4 shrink-0" aria-hidden />
                        <span className="truncate">返回创作工作台</span>
                    </Link>
                </div>
            </aside>
            <main
                id="admin-main-scroll"
                className="flex min-h-0 min-w-0 flex-1 flex-col overflow-y-auto overflow-x-hidden bg-[var(--user-page-bg)] text-foreground"
            >
                <Outlet />
            </main>
        </div>
    );
}

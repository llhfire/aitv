import { lazy, Suspense, type ReactNode } from "react";
import { Navigate, type RouteObject } from "react-router";

import { FullScreenLoader, WorkspaceRouteLoader } from "@/components/ui/aceternity/full-screen-loader";
import {
    loadAdminAnalyticsPage,
    loadAdminAuditsPage,
    loadAdminLayout,
    loadAdminModelsPage,
    loadAdminOrgsPage,
    loadAdminPricingPage,
    loadAdminPromotionsPage,
    loadAdminTasksPage,
    loadAdminUsersPage,
} from "@/lib/workspace-route-modules";
import RouteErrorPage from "@/pages/route-error";

const AdminLayout = lazy(loadAdminLayout);
const AdminAnalyticsPage = lazy(loadAdminAnalyticsPage);
const AdminUsersPage = lazy(loadAdminUsersPage);
const AdminOrgsPage = lazy(loadAdminOrgsPage);
const AdminPricingPage = lazy(loadAdminPricingPage);
const AdminPromotionsPage = lazy(loadAdminPromotionsPage);
const AdminTasksPage = lazy(loadAdminTasksPage);
const AdminModelsPage = lazy(loadAdminModelsPage);
const AdminAuditsPage = lazy(loadAdminAuditsPage);

function deferred(element: ReactNode) {
    return <Suspense fallback={<WorkspaceRouteLoader />}>{element}</Suspense>;
}

export const ADMIN_CHILD_PATHS = [
    "analytics",
    "users",
    "orgs",
    "pricing",
    "promotions",
    "tasks",
    "models",
    "audits",
] as const;

export type AdminChildPath = (typeof ADMIN_CHILD_PATHS)[number];

export const adminConsoleRoutes: RouteObject[] = [
    {
        path: "/admin",
        element: (
            <Suspense fallback={<FullScreenLoader label="正在打开运营管理后台" detail="准备控制台页面" />}>
                <AdminLayout />
            </Suspense>
        ),
        errorElement: <RouteErrorPage />,
        children: [
            { index: true, element: <Navigate to="/admin/analytics" replace /> },
            { path: "analytics", element: deferred(<AdminAnalyticsPage />) },
            { path: "users", element: deferred(<AdminUsersPage />) },
            { path: "orgs", element: deferred(<AdminOrgsPage />) },
            { path: "pricing", element: deferred(<AdminPricingPage />) },
            { path: "promotions", element: deferred(<AdminPromotionsPage />) },
            { path: "tasks", element: deferred(<AdminTasksPage />) },
            { path: "models", element: deferred(<AdminModelsPage />) },
            { path: "audits", element: deferred(<AdminAuditsPage />) },
        ],
    },
    // 兼容旧运营入口：统一跳转到新版运营管理后台。
    { path: "/operations", element: <Navigate to="/admin" replace /> },
];

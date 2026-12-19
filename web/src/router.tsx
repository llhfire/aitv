import { lazy, Suspense, useEffect, type ReactNode } from "react";
import { Navigate, Outlet, useLocation, useNavigate, useParams } from "react-router";

import { createWorkspaceRouter } from "@/lib/app-routing";
import "@/lib/plugins/builtin";
import { syncActiveClientPlugins } from "@/lib/plugins/plugin-client-loader";
import { setPluginHostNavigator } from "@/lib/plugins/plugin-host-runtime";
import { usePluginSlot } from "@/lib/plugins/slot-registry";
import { FullScreenLoader, WorkspaceRouteLoader } from "@/components/ui/aceternity/full-screen-loader";
import {
    loadAssetsPage,
    loadCanvasPage,
    loadCanvasProjectPage,
    loadCreatePage,
    loadCreditsPage,
    loadPluginsPage,
    loadPromoterPage,
    loadSkillsPage,
} from "@/lib/workspace-route-modules";
import { adminConsoleRoutes } from "@/pages/admin/admin-routes";
import { CanvasRefreshShell } from "@/pages/canvas/canvas-refresh-shell";
import { creativeCommerceRoutes } from "@/pages/creative/creative-commerce-routes";
import RouteErrorPage from "@/pages/route-error";

const MarketingStudioPage = lazy(() => import("@/pages/creative/marketing-studio"));
const DramaStudioPage = lazy(() => import("@/pages/creative/drama-studio"));
const AdSkitStudioPage = lazy(() => import("@/pages/creative/ad-skit-studio"));
const AdReferenceStudioPage = lazy(() => import("@/pages/creative/ad-reference-studio"));
const StudioListPage = lazy(() => import("@/pages/creative/studio-list-page"));
const StudioJobDetailPage = lazy(() => import("@/pages/creative/studio-job-detail-page"));
const CreativeToolboxPage = lazy(() => import("@/pages/creative/creative-toolbox"));
const CreativeTaskCenterPage = lazy(() => import("@/pages/creative/task-center"));
const CreditsPage = lazy(loadCreditsPage);
const PromoterPage = lazy(loadPromoterPage);
const AssetsPage = lazy(loadAssetsPage);
const CanvasPage = lazy(loadCanvasPage);
const CanvasProjectPage = lazy(loadCanvasProjectPage);
const CreativeLibraryPage = lazy(() => import("@/pages/creative-library"));
const CreativeArchivePage = lazy(() => import("@/pages/creative-archive"));
const CreatePage = lazy(loadCreatePage);
const NotFound = lazy(() => import("@/pages/not-found"));
const PluginsPage = lazy(loadPluginsPage);
const SettingsPage = lazy(() => import("@/pages/settings"));
const SkillsPage = lazy(loadSkillsPage);
const UserLayout = lazy(() => import("@/layouts/user-layout"));
const RequireFeature = lazy(() => import("@/components/workspace/require-feature").then((module) => ({ default: module.RequireFeature })));

function deferred(element: ReactNode) {
    return <Suspense fallback={<WorkspaceRouteLoader />}>{element}</Suspense>;
}

function fullScreenDeferred(element: ReactNode) {
    return <Suspense fallback={<FullScreenLoader label="正在打开创作空间" detail="准备当前页面" />}>{element}</Suspense>;
}

function WorkspaceLayout() {
    const { pathname } = useLocation();
    const navigate = useNavigate();
    useEffect(() => {
        setPluginHostNavigator((targetPath) => {
            void navigate(targetPath);
        });
        return () => {
            setPluginHostNavigator(null);
        };
    }, [navigate]);
    const isCanvasProjectRoute = pathname.startsWith("/canvas/");
    const fallback = isCanvasProjectRoute ? <CanvasRefreshShell /> : <FullScreenLoader label="正在打开创作空间" detail="准备当前页面" />;
    return <Suspense fallback={fallback}><UserLayout><Outlet /></UserLayout></Suspense>;
}

function LegacyProjectRedirectRoute() {
    const { projectId } = useParams();
    return <Navigate to={projectId ? `/canvas/${projectId}` : "/canvas"} replace />;
}

function PluginHostPageRoute() {
    const { pluginId = "", "*": subpath = "" } = useParams();
    useEffect(() => {
        syncActiveClientPlugins();
    }, [pluginId]);
    const pageEntries = usePluginSlot("app.page");
    const normalizedSubpath = subpath.replace(/^\/+|\/+$/g, "");
    const matched =
        pageEntries.find(
            (entry) =>
                entry.pluginId === pluginId &&
                (entry.payload.path || "").replace(/^\/+|\/+$/g, "") === normalizedSubpath,
        ) ?? pageEntries.find((entry) => entry.pluginId === pluginId);

    if (!matched) {
        return deferred(<NotFound />);
    }
    const PageComp = matched.payload.component;
    return deferred(<PageComp pluginId={pluginId} subpath={normalizedSubpath} />);
}

/**
 * DEV 专用实验室路由。
 *
 * lazy(() => import(...)) 写在函数体内，而不是模块顶层常量：
 * 生产构建时 import.meta.env.DEV 被替换为 false，本函数随之不可达，
 * 摇树会连同其中的动态 import 一起删除，实验室代码不进入生产依赖图。
 * 若把 lazy 提到模块顶层，动态 import 会被静态分析成真实 chunk 并打进 dist。
 */
function devRoutes() {
    const AssistantPanelLab = lazy(() => import("@/pages/dev/assistant-panel-lab"));
    return [
        { path: "/dev/assistant-panel", element: fullScreenDeferred(<AssistantPanelLab />), errorElement: <RouteErrorPage /> },
    ];
}

export const router = createWorkspaceRouter([
    ...(import.meta.env.DEV ? devRoutes() : []),
    ...adminConsoleRoutes,
    {
        element: <WorkspaceLayout />,
        errorElement: <RouteErrorPage />,
        children: [
            { path: "/", element: deferred(<CreatePage />) },
            { path: "/home", element: <Navigate to="/" replace /> },
            { path: "/create", element: deferred(<CreatePage />) },
            { path: "/launch", element: deferred(<CreatePage />) },
            {
                path: "/tasks",
                element: deferred(<CreativeTaskCenterPage />),
            },
            { path: "/studio/oneclick", element: <Navigate to="/studio/marketing" replace /> },
            ...creativeCommerceRoutes,
            { path: "/studio/marketing", element: deferred(<StudioListPage kind="marketing-studio" />) },
            { path: "/studio/marketing/new", element: deferred(<MarketingStudioPage />) },
            { path: "/studio/marketing/:jobId", element: deferred(<StudioJobDetailPage kind="marketing-studio" />) },
            { path: "/studio/drama", element: deferred(<StudioListPage kind="drama-studio" />) },
            { path: "/studio/drama/new", element: deferred(<DramaStudioPage />) },
            { path: "/studio/drama/:jobId", element: deferred(<StudioJobDetailPage kind="drama-studio" />) },
            { path: "/studio/skit", element: deferred(<StudioListPage kind="ad-skit" />) },
            { path: "/studio/skit/new", element: deferred(<AdSkitStudioPage />) },
            { path: "/studio/skit/:jobId", element: deferred(<StudioJobDetailPage kind="ad-skit" />) },
            { path: "/studio/reference", element: deferred(<StudioListPage kind="ad-reference" />) },
            { path: "/studio/reference/new", element: deferred(<AdReferenceStudioPage />) },
            { path: "/studio/reference/:jobId", element: deferred(<StudioJobDetailPage kind="ad-reference" />) },
            { path: "/studio/tools", element: deferred(<CreativeToolboxPage />) },
            { path: "/library", element: deferred(<CreativeLibraryPage />) },
            { path: "/credits", element: deferred(<CreditsPage />) },
            { path: "/promoter", element: deferred(<PromoterPage />) },
            { path: "/archive", element: deferred(<CreativeArchivePage />) },
            { path: "/assets", element: deferred(<AssetsPage />) },
            { path: "/skills", element: deferred(<SkillsPage />) },
            { path: "/skill", element: <Navigate to="/skills" replace /> },
            { path: "/skills/reference", element: <Navigate to="/" replace /> },
            {
                path: "/plugins",
                element: deferred(<RequireFeature feature="pluginCenterEnabled"><PluginsPage /></RequireFeature>),
            },
            {
                path: "/plugins/eagle",
                element: <Navigate to="/p/beeftv-plugin-eagle-asset-connector" replace />,
            },
            {
                path: "/p/eagle-asset-connector",
                element: <Navigate to="/p/beeftv-plugin-eagle-asset-connector" replace />,
            },
            {
                path: "/p/:pluginId",
                element: deferred(<RequireFeature feature="pluginCenterEnabled"><PluginHostPageRoute /></RequireFeature>),
            },
            {
                path: "/p/:pluginId/*",
                element: deferred(<RequireFeature feature="pluginCenterEnabled"><PluginHostPageRoute /></RequireFeature>),
            },
            { path: "/settings", element: deferred(<SettingsPage />) },
            { path: "/agents", element: <Navigate to="/settings?section=mcp" replace /> },
            {
                path: "/projects",
                element: deferred(<CanvasPage />),
            },
            // LibTV 使用单数 `/project` 作为项目库入口；直接渲染本地项目库，
            // 保留原始 URL，避免像素复刻时出现一次重定向造成的布局/加载闪烁。
            {
                path: "/project",
                element: deferred(<CanvasPage />),
            },
            { path: "/projects/:projectId", element: <LegacyProjectRedirectRoute /> },
            { path: "/projects/:projectId/*", element: <LegacyProjectRedirectRoute /> },
            { path: "/project/:projectId", element: <LegacyProjectRedirectRoute /> },
            { path: "/project/:projectId/*", element: <LegacyProjectRedirectRoute /> },
            { path: "/canvas", element: deferred(<CanvasPage />) },
            { path: "/canvas/:id", element: <CanvasProjectPage /> },
        ],
    },
    { path: "*", element: fullScreenDeferred(<NotFound />) },
]);

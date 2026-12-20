const workspaceRouteLoaders = {
    assets: () => import("@/pages/assets"),
    canvas: () => import("@/pages/canvas"),
    create: () => import("@/pages/create"),
    plugins: () => import("@/pages/plugins"),
    skills: () => import("@/pages/skills/marketplace"),
    credits: () => import("@/pages/creative/credits-page"),
    promoter: () => import("@/pages/creative/promoter-page"),
};

export const loadAssetsPage = workspaceRouteLoaders.assets;
export const loadCanvasPage = workspaceRouteLoaders.canvas;
export const loadCanvasProjectPage = () => import("@/pages/canvas/project");
export const loadCreatePage = workspaceRouteLoaders.create;
export const loadPluginsPage = workspaceRouteLoaders.plugins;
export const loadSkillsPage = workspaceRouteLoaders.skills;
export const loadCreditsPage = workspaceRouteLoaders.credits;
export const loadPromoterPage = workspaceRouteLoaders.promoter;

const adminRouteLoaders = {
    layout: () => import("@/pages/admin/admin-layout"),
    analytics: () => import("@/pages/admin/admin-analytics-page"),
    users: () => import("@/pages/admin/admin-users-page"),
    orgs: () => import("@/pages/admin/admin-orgs-page"),
    pricing: () => import("@/pages/admin/admin-pricing-page"),
    promotions: () => import("@/pages/admin/admin-promotions-page"),
    tasks: () => import("@/pages/admin/admin-tasks-page"),
    models: () => import("@/pages/admin/admin-models-page"),
    audits: () => import("@/pages/admin/admin-audits-page"),
};

export type AdminRouteSegment = keyof typeof adminRouteLoaders;

export const loadAdminLayout = adminRouteLoaders.layout;
export const loadAdminAnalyticsPage = adminRouteLoaders.analytics;
export const loadAdminUsersPage = adminRouteLoaders.users;
export const loadAdminOrgsPage = adminRouteLoaders.orgs;
export const loadAdminPricingPage = adminRouteLoaders.pricing;
export const loadAdminPromotionsPage = adminRouteLoaders.promotions;
export const loadAdminTasksPage = adminRouteLoaders.tasks;
export const loadAdminModelsPage = adminRouteLoaders.models;
export const loadAdminAuditsPage = adminRouteLoaders.audits;

/** 解析 `/admin/*` 路径对应的预加载模块（始终包含运营后台壳层）。 */
export function adminPreloadSegments(pathnameOrSlug: string): AdminRouteSegment[] {
    const pathname = pathnameOrSlug.split(/[?#]/, 1)[0];
    if (pathname === "/operations") return ["layout", "analytics"];
    const [root, segment] = pathname.split("/").filter(Boolean);
    if (root !== "admin") return [];
    const page: AdminRouteSegment =
        segment && Object.hasOwn(adminRouteLoaders, segment) && segment !== "layout"
            ? (segment as AdminRouteSegment)
            : "analytics";
    return page === "layout" ? ["layout"] : ["layout", page];
}

const studioPathLoaders: Record<string, () => Promise<unknown>> = {
    "/studio/tools": () => import("@/pages/creative/creative-toolbox"),
    "/studio/commerce": () => import("@/pages/creative/creative-commerce"),
};

export function preloadWorkspaceRoute(pathnameOrSlug: string) {
    const adminSegments = adminPreloadSegments(pathnameOrSlug);
    if (adminSegments.length > 0) {
        for (const segment of adminSegments) {
            // Preloading is optional. The route still owns module-loading errors.
            void adminRouteLoaders[segment]().catch(() => undefined);
        }
        return;
    }
    const pathname = pathnameOrSlug.split(/[?#]/, 1)[0];
    const studioLoader = studioPathLoaders[pathname] ?? (pathname.startsWith("/studio/commerce/") ? studioPathLoaders["/studio/commerce"] : undefined);
    if (studioLoader) {
        void studioLoader().catch(() => undefined);
        return;
    }
    const [segment, projectId] = pathname.split("/").filter(Boolean);
    const slug = segment === "launch" || !segment ? "create" : segment;
    const isCanvasRoute = slug === "project" || slug === "projects" || slug === "canvas";
    const load = isCanvasRoute
        ? projectId ? loadCanvasProjectPage : loadCanvasPage
        : Object.hasOwn(workspaceRouteLoaders, slug) ? workspaceRouteLoaders[slug as keyof typeof workspaceRouteLoaders] : undefined;
    // Preloading is optional. The route still owns module-loading errors.
    if (load) void load().catch(() => undefined);
}

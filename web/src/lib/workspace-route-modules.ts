const workspaceRouteLoaders = {
    assets: () => import("@/pages/assets"),
    canvas: () => import("@/pages/canvas"),
    create: () => import("@/pages/create"),
    plugins: () => import("@/pages/plugins"),
    skills: () => import("@/pages/skills/marketplace"),
};

export const loadAssetsPage = workspaceRouteLoaders.assets;
export const loadCanvasPage = workspaceRouteLoaders.canvas;
export const loadCanvasProjectPage = () => import("@/pages/canvas/project");
export const loadCreatePage = workspaceRouteLoaders.create;
export const loadPluginsPage = workspaceRouteLoaders.plugins;
export const loadSkillsPage = workspaceRouteLoaders.skills;

const studioPathLoaders: Record<string, () => Promise<unknown>> = {
    "/studio/tools": () => import("@/pages/creative/creative-toolbox"),
    "/studio/commerce": () => import("@/pages/creative/creative-commerce"),
};

export function preloadWorkspaceRoute(pathnameOrSlug: string) {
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

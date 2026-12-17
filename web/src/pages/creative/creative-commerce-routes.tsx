import { lazy, Suspense, type ReactNode } from "react";

import { WorkspaceRouteLoader } from "@/components/ui/aceternity/full-screen-loader";

const CreativeCommercePage = lazy(() => import("./creative-commerce"));

export const CREATIVE_COMMERCE_PATHS = {
    list: "/studio/commerce",
    detail: "/studio/commerce/:projectId",
} as const;

function deferred(element: ReactNode) {
    return <Suspense fallback={<WorkspaceRouteLoader />}>{element}</Suspense>;
}

export const creativeCommerceRoutes = [
    { path: CREATIVE_COMMERCE_PATHS.list, element: deferred(<CreativeCommercePage />) },
    { path: CREATIVE_COMMERCE_PATHS.detail, element: deferred(<CreativeCommercePage />) },
];

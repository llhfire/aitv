import { useCallback, useSyncExternalStore } from "react";

function subscribeToQuery(query: string) {
    return (onStoreChange: () => void) => {
        if (typeof window === "undefined" || typeof window.matchMedia !== "function") return () => {};
        const media = window.matchMedia(query);
        media.addEventListener("change", onStoreChange);
        return () => media.removeEventListener("change", onStoreChange);
    };
}

function queryMatches(query: string): boolean {
    if (typeof window === "undefined" || typeof window.matchMedia !== "function") return false;
    return window.matchMedia(query).matches;
}

export function useMediaQuery(query: string): boolean {
    const subscribe = useCallback(subscribeToQuery(query), [query]);
    const getSnapshot = useCallback(() => queryMatches(query), [query]);
    return useSyncExternalStore(subscribe, getSnapshot, () => false);
}

export const MOBILE_VIEWPORT_QUERY = "(max-width: 767px)";

export function useIsMobileViewport(): boolean {
    return useMediaQuery(MOBILE_VIEWPORT_QUERY);
}

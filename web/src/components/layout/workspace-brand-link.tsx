import { Link } from "react-router";

import { BrandLogoFrame } from "@/components/brand/brand-logo";
import { isCreativePreviewMode } from "@/services/workspace-mode";
import { DEFAULT_PUBLIC_APPEARANCE, useAppearanceStore } from "@/stores/use-appearance-store";

export function WorkspaceBrandLink({ className, showWordmark, onNavigate }: {
    className: string;
    showWordmark?: boolean;
    onNavigate?: () => void;
}) {
    const brandName = useAppearanceStore((state) => state.appearance.brandName);
    const content = (
            <span className="flex min-w-0 items-center gap-2">
                <BrandLogoFrame
                    className="app-workspace-brand-mark grid size-7 shrink-0 place-items-center rounded-[var(--r-sm)]"
                    logoClassName="size-5 object-contain"
                    fallback={<span className="app-workspace-brand-placeholder" aria-hidden>创</span>}
                />
                {showWordmark ? (
                    <span className="flex min-w-0">
                        <span
                            className="app-workspace-brand-wordmark leading-none font-semibold"
                            data-default-brand={brandName === DEFAULT_PUBLIC_APPEARANCE.brandName || undefined}
                        >
                            {brandName}
                        </span>
                    </span>
                ) : null}
            </span>
    );
    return isCreativePreviewMode() ? (
        <Link to="/canvas" onClick={onNavigate} className={className} aria-label={`${brandName}画布`}>{content}</Link>
    ) : (
        <Link to="/" onClick={onNavigate} className={className} aria-label={`${brandName}首页`}>{content}</Link>
    );
}

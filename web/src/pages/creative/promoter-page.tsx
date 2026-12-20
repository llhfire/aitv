import { BarChart3, Link2, Loader2, Megaphone, Package, ShoppingBag, Video } from "lucide-react";
import { useCallback, useEffect, useState } from "react";

import { PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { Callout } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import { useIsMobileViewport } from "@/hooks/use-media-query";
import { getPromoterAssignments, getPromoterStats, type PromoterAssignment, type PromoterStats } from "@/services/api/creative-promoter";
import { errorMessageOf } from "@/services/api/creative-oneclick";
import { formatDateTime } from "./commerce-workbench-shared";

function formatPrice(value: number): string {
    if (!Number.isFinite(value) || value <= 0) return "—";
    return `¥${value.toFixed(2)}`;
}

function StatCard({ label, value, hint, icon: Icon }: { label: string; value: string; hint?: string; icon: typeof Package }) {
    return (
        <div className="rounded-xl border border-border bg-surface p-4 sm:p-5">
            <div className="flex items-center gap-2 text-[var(--fs-caption)] text-muted-foreground">
                <Icon className="size-4" aria-hidden />
                {label}
            </div>
            <p className="mt-2 text-[28px]/[36px] font-semibold tabular-nums text-foreground">{value}</p>
            {hint ? <p className="mt-1 text-[var(--fs-caption)] text-muted-foreground">{hint}</p> : null}
        </div>
    );
}

function ProductCard({ product }: { product: PromoterAssignment }) {
    return (
        <article className="flex min-w-0 flex-col overflow-hidden rounded-xl border border-border bg-surface">
            <div className="flex h-32 items-center justify-center overflow-hidden bg-surface-secondary">
                {product.coverUrl ? (
                    <img
                        src={product.coverUrl}
                        alt={`${product.productTitle} 商品图`}
                        loading="lazy"
                        className="h-full w-full object-cover"
                    />
                ) : (
                    <ShoppingBag className="size-8 text-muted-foreground" aria-hidden />
                )}
            </div>
            <div className="flex flex-1 flex-col gap-2 p-3.5">
                <div className="min-w-0">
                    <p className="truncate text-[var(--fs-body)] font-medium text-foreground" title={product.productTitle}>
                        {product.productTitle}
                    </p>
                    {product.shortTitle && product.shortTitle !== product.productTitle ? (
                        <p className="mt-0.5 truncate text-[var(--fs-caption)] text-muted-foreground" title={product.shortTitle}>
                            {product.shortTitle}
                        </p>
                    ) : null}
                </div>
                <div className="flex flex-wrap items-center gap-1.5 text-[var(--fs-caption)]">
                    <span className="rounded-md border border-border bg-surface-secondary px-1.5 py-0.5 tabular-nums text-foreground">
                        {formatPrice(product.salePrice)}
                    </span>
                    {product.category ? (
                        <span className="rounded-md border border-border bg-surface-secondary px-1.5 py-0.5 text-muted-foreground">
                            {product.category}
                        </span>
                    ) : null}
                    {product.shopName ? (
                        <span className="truncate rounded-md border border-border bg-surface-secondary px-1.5 py-0.5 text-muted-foreground">
                            {product.shopName}
                        </span>
                    ) : null}
                </div>
                <dl className="grid grid-cols-2 gap-2 rounded-lg border border-border bg-surface-secondary p-2.5 text-[var(--fs-caption)]">
                    <div>
                        <dt className="text-muted-foreground">关联带货项目</dt>
                        <dd className="mt-0.5 text-[var(--fs-body)] font-medium tabular-nums text-foreground">
                            {product.relatedProjectCount}
                        </dd>
                    </div>
                    <div>
                        <dt className="text-muted-foreground">生成视频数</dt>
                        <dd className="mt-0.5 text-[var(--fs-body)] font-medium tabular-nums text-foreground">
                            {product.relatedVideoCount}
                        </dd>
                    </div>
                </dl>
                {product.note ? (
                    <p className="text-[var(--fs-caption)] leading-5 text-muted-foreground [overflow-wrap:anywhere]">{product.note}</p>
                ) : null}
                <div className="mt-auto flex flex-wrap items-center justify-between gap-2 text-[var(--fs-caption)] text-muted-foreground">
                    <span className="font-mono text-[12px]/[20px] [overflow-wrap:anywhere]" title={product.productId}>
                        {product.productId}
                    </span>
                    <span className="whitespace-nowrap tabular-nums">分配于 {formatDateTime(product.createdAt)}</span>
                </div>
            </div>
        </article>
    );
}

export default function PromoterPage() {
    const isMobile = useIsMobileViewport();
    const [assignments, setAssignments] = useState<PromoterAssignment[]>([]);
    const [stats, setStats] = useState<PromoterStats | null>(null);
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState("");

    const load = useCallback(async (signal?: AbortSignal) => {
        setLoading(true);
        setError("");
        try {
            const [assignmentsData, statsData] = await Promise.all([
                getPromoterAssignments(signal),
                getPromoterStats(signal),
            ]);
            if (signal?.aborted) return;
            setAssignments(Array.isArray(assignmentsData.assignments) ? assignmentsData.assignments : []);
            setStats(statsData);
        } catch (err) {
            if (signal?.aborted) return;
            setError(errorMessageOf(err, "推广工作台加载失败，请稍后重试。"));
        } finally {
            if (!signal?.aborted) setLoading(false);
        }
    }, []);

    useEffect(() => {
        const controller = new AbortController();
        void load(controller.signal);
        return () => controller.abort();
    }, [load]);

    if (isMobile) {
        return (
            <WorkspacePage>
                <PageHeader title="推广工作台" description="推广员的专属工作台，管理已分配的推广商品并查看关联生成数据。" />
                <div className="mt-4">
                    <Callout tone="info" title="请在电脑端打开使用">
                        推广工作台仅支持电脑端访问，手机端可继续使用带货创作、任务查看与素材管理。
                    </Callout>
                </div>
            </WorkspacePage>
        );
    }

    const attributionPending = stats?.attributionStatus === "pending_integration";

    return (
        <WorkspacePage>
            <PageHeader
                title="推广工作台"
                description="仅展示当前推广员账号自己的推广商品与关联视频生成数据，与其他推广员数据相互隔离。"
                actions={
                    <button
                        type="button"
                        onClick={() => void load()}
                        disabled={loading}
                        className="inline-flex h-9 items-center gap-1.5 rounded-lg border border-border bg-surface px-3 text-[var(--fs-caption)] font-medium text-foreground hover:bg-surface-hover disabled:opacity-50"
                    >
                        {loading ? <Loader2 className="size-4 animate-spin" aria-hidden /> : <BarChart3 className="size-4" aria-hidden />}
                        刷新数据
                    </button>
                }
            />

            {error ? (
                <div className="mt-4">
                    <Callout tone="error" onClose={() => setError("")}>
                        <span role="alert">{error}</span>
                    </Callout>
                </div>
            ) : null}

            <section className="mt-4 grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-4" aria-label="推广数据概览">
                <StatCard
                    label="我的推广商品"
                    value={String(stats?.assignedProductCount ?? 0)}
                    hint="由运营后台分配归属"
                    icon={Package}
                />
                <StatCard
                    label="关联带货项目"
                    value={String(stats?.relatedProjectCount ?? 0)}
                    hint="本人名下匹配推广商品的项目"
                    icon={Link2}
                />
                <StatCard
                    label="关联视频生成数"
                    value={String(stats?.relatedVideoCount ?? 0)}
                    hint="本人项目已生成的成片数量"
                    icon={Video}
                />
                <StatCard
                    label="线索 / 订单 / GMV"
                    value={attributionPending ? "待接入" : String(stats?.orderCount ?? 0)}
                    hint={attributionPending ? "需要电商订单归因回调接入后回填" : "已对接归因数据"}
                    icon={Megaphone}
                />
            </section>

            <section className="mt-4 rounded-xl border border-border bg-surface p-4 sm:p-5" aria-label="我的推广商品">
                <div className="flex flex-wrap items-center justify-between gap-2">
                    <div>
                        <h2 className="text-[var(--fs-body)] font-medium text-foreground">我的推广商品</h2>
                        <p className="mt-1 text-[var(--fs-caption)] text-muted-foreground">
                            共 {assignments.length} 个已归属商品，点击下方卡片可查看商品信息与关联生成数据。
                        </p>
                    </div>
                </div>

                {loading && assignments.length === 0 ? (
                    <div className="mt-4 flex items-center justify-center gap-2 rounded-lg border border-dashed border-border py-12 text-[var(--fs-caption)] text-muted-foreground" role="status">
                        <Loader2 className="size-4 animate-spin" aria-hidden />
                        正在加载推广数据…
                    </div>
                ) : !loading && assignments.length === 0 && !error ? (
                    <div className="mt-4">
                        <EmptyState
                            icon={ShoppingBag}
                            title="暂无归属推广商品"
                            description="请联系运营人员为当前推广员账号分配推广商品。"
                        />
                    </div>
                ) : (
                    <div className="mt-3 grid grid-cols-1 gap-3 md:grid-cols-2 xl:grid-cols-3">
                        {assignments.map((product) => (
                            <ProductCard key={product.id} product={product} />
                        ))}
                    </div>
                )}
            </section>
        </WorkspacePage>
    );
}

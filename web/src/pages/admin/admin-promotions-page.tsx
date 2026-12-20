import { Button, Input, Select } from "antd";
import { Loader2, Plus, RotateCw, Search, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";

import type { AdminAccountItem, AdminPromotionAssignment } from "@/services/api/creative-admin";
import {
    createAdminPromotionAssignment,
    deleteAdminPromotionAssignment,
    listAdminPromotionAssignments,
    listAdminUsers,
} from "@/services/api/creative-admin";

import {
    AdminField,
    AdminForbidden,
    AdminModal,
    AdminNotice,
    AdminPage,
    AdminPagination,
    AdminSection,
    AdminTable,
    freshRequestSignal,
    useAdminQuery,
    type AdminColumn,
    type AdminNoticePayload,
} from "./admin-shared";
import { adminErrorMessage, formatDateTime } from "./admin-utils";

function formatPrice(value: number): string {
    if (!Number.isFinite(value) || value <= 0) return "—";
    return `¥${value.toFixed(2)}`;
}

function CreateAssignmentDialog({
    open,
    promoters,
    promotersLoading,
    onClose,
    onCreated,
}: {
    open: boolean;
    promoters: AdminAccountItem[];
    promotersLoading: boolean;
    onClose: () => void;
    onCreated: (notice: AdminNoticePayload) => void;
}) {
    const [promoterUserId, setPromoterUserId] = useState("");
    const [productId, setProductId] = useState("");
    const [productTitle, setProductTitle] = useState("");
    const [shortTitle, setShortTitle] = useState("");
    const [category, setCategory] = useState("");
    const [shopName, setShopName] = useState("");
    const [coverUrl, setCoverUrl] = useState("");
    const [salePrice, setSalePrice] = useState("");
    const [note, setNote] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        if (!open) return;
        setPromoterUserId("");
        setProductId("");
        setProductTitle("");
        setShortTitle("");
        setCategory("");
        setShopName("");
        setCoverUrl("");
        setSalePrice("");
        setNote("");
        setBusy(false);
        setError("");
    }, [open]);

    async function handleSubmit() {
        if (busy) return;
        setError("");
        const trimmedPromoter = promoterUserId.trim();
        const trimmedProductId = productId.trim();
        const trimmedTitle = productTitle.trim();
        if (!trimmedPromoter) {
            setError("请选择推广员账号。");
            return;
        }
        if (!/^[A-Za-z0-9][A-Za-z0-9_.:-]{0,127}$/.test(trimmedProductId)) {
            setError("商品 ID 需为 1–128 位字母、数字或 _ . : - 字符，且以字母或数字开头。");
            return;
        }
        if (!trimmedTitle || trimmedTitle.length > 200) {
            setError("请填写 1–200 个字符的商品名称。");
            return;
        }
        if (shortTitle.length > 120 || category.length > 80 || shopName.length > 120 || note.length > 500) {
            setError("商品名称/分类/店铺/备注长度超出限制，请精简后重试。");
            return;
        }
        const priceValue = salePrice.trim() === "" ? 0 : Number(salePrice);
        if (!Number.isFinite(priceValue) || priceValue < 0 || priceValue > 10000000) {
            setError("售价需为 0–10000000 之间的数字。");
            return;
        }
        if (coverUrl.trim()) {
            try {
                const parsed = new URL(coverUrl.trim());
                if (parsed.protocol !== "http:" && parsed.protocol !== "https:") throw new Error("bad protocol");
            } catch {
                setError("商品主图需为 http/https 开头的完整链接，或留空。");
                return;
            }
        }
        setBusy(true);
        try {
            const result = await createAdminPromotionAssignment(
                {
                    promoterUserId: trimmedPromoter,
                    productId: trimmedProductId,
                    productTitle: trimmedTitle,
                    ...(shortTitle.trim() ? { shortTitle: shortTitle.trim() } : {}),
                    ...(category.trim() ? { category: category.trim() } : {}),
                    ...(shopName.trim() ? { shopName: shopName.trim() } : {}),
                    ...(coverUrl.trim() ? { coverUrl: coverUrl.trim() } : {}),
                    ...(priceValue > 0 ? { salePrice: priceValue } : {}),
                    ...(note.trim() ? { note: note.trim() } : {}),
                },
                freshRequestSignal(),
            );
            onCreated({ tone: "success", text: `商品「${result.assignment.productTitle}」已分配给推广员。` });
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "分配推广归属失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={open}
            title="分配推广归属"
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText="确认分配"
            busy={busy}
            width={600}
        >
            <AdminField label="推广员账号" htmlFor="admin-promotion-promoter" hint="仅可选择平台角色为推广员的账号。">
                <Select
                    id="admin-promotion-promoter"
                    className="w-full"
                    value={promoterUserId || undefined}
                    loading={promotersLoading}
                    placeholder="选择推广员"
                    aria-label="推广员账号"
                    options={promoters.map((account) => ({
                        value: account.id,
                        label: `${account.username}${account.displayName ? `（${account.displayName}）` : ""}${account.disabled ? " · 已禁用" : ""}`,
                    }))}
                    onChange={(value) => setPromoterUserId(String(value || ""))}
                />
            </AdminField>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <AdminField label="商品 ID" htmlFor="admin-promotion-product-id" hint="与带货项目中的商品 ID 一致时才会统计关联视频。">
                    <Input
                        id="admin-promotion-product-id"
                        value={productId}
                        onChange={(event) => setProductId(event.target.value)}
                        placeholder="例如 37281920"
                        aria-label="商品 ID"
                    />
                </AdminField>
                <AdminField label="商品名称" htmlFor="admin-promotion-title">
                    <Input
                        id="admin-promotion-title"
                        value={productTitle}
                        onChange={(event) => setProductTitle(event.target.value)}
                        maxLength={200}
                        placeholder="商品完整标题"
                        aria-label="商品名称"
                    />
                </AdminField>
                <AdminField label="商品短标题（可选）" htmlFor="admin-promotion-short">
                    <Input
                        id="admin-promotion-short"
                        value={shortTitle}
                        onChange={(event) => setShortTitle(event.target.value)}
                        maxLength={120}
                        aria-label="商品短标题"
                    />
                </AdminField>
                <AdminField label="商品分类（可选）" htmlFor="admin-promotion-category">
                    <Input
                        id="admin-promotion-category"
                        value={category}
                        onChange={(event) => setCategory(event.target.value)}
                        maxLength={80}
                        aria-label="商品分类"
                    />
                </AdminField>
                <AdminField label="店铺名称（可选）" htmlFor="admin-promotion-shop">
                    <Input
                        id="admin-promotion-shop"
                        value={shopName}
                        onChange={(event) => setShopName(event.target.value)}
                        maxLength={120}
                        aria-label="店铺名称"
                    />
                </AdminField>
                <AdminField label="售价（元，可选）" htmlFor="admin-promotion-price">
                    <Input
                        id="admin-promotion-price"
                        value={salePrice}
                        onChange={(event) => setSalePrice(event.target.value)}
                        type="number"
                        min={0}
                        step="0.01"
                        aria-label="售价"
                    />
                </AdminField>
            </div>
            <AdminField label="商品主图链接（可选）" htmlFor="admin-promotion-cover">
                <Input
                    id="admin-promotion-cover"
                    value={coverUrl}
                    onChange={(event) => setCoverUrl(event.target.value)}
                    placeholder="https://..."
                    aria-label="商品主图链接"
                />
            </AdminField>
            <AdminField label="备注（可选）" htmlFor="admin-promotion-note">
                <Input.TextArea
                    id="admin-promotion-note"
                    value={note}
                    onChange={(event) => setNote(event.target.value)}
                    maxLength={500}
                    rows={2}
                    aria-label="归属备注"
                />
            </AdminField>
            {promoters.length === 0 && !promotersLoading ? (
                <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    暂无推广员账号，请先在「用户管理」中创建或将账号平台角色调整为推广员。
                </p>
            ) : null}
            {error ? <p role="alert" className="text-[var(--fs-caption)] leading-[18px] text-status-error">{error}</p> : null}
        </AdminModal>
    );
}

export default function AdminPromotionsPage() {
    const [queryDraft, setQueryDraft] = useState("");
    const [query, setQuery] = useState("");
    const [promoterFilter, setPromoterFilter] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [notice, setNotice] = useState<AdminNoticePayload | null>(null);
    const [createOpen, setCreateOpen] = useState(false);
    const [deleteTarget, setDeleteTarget] = useState<AdminPromotionAssignment | null>(null);
    const [deleteBusy, setDeleteBusy] = useState(false);
    const [deleteError, setDeleteError] = useState("");

    useEffect(() => {
        const timer = window.setTimeout(() => {
            setQuery(queryDraft.trim());
            setPage(1);
        }, 300);
        return () => window.clearTimeout(timer);
    }, [queryDraft]);

    const result = useAdminQuery(
        (signal) =>
            listAdminPromotionAssignments(
                {
                    query: query || undefined,
                    promoterUserId: promoterFilter || undefined,
                    page,
                    pageSize,
                },
                signal,
            ),
        [query, promoterFilter, page, pageSize],
        "推广归属列表加载失败，请稍后重试。",
    );

    const promotersResult = useAdminQuery(
        (signal) => listAdminUsers({ role: "promoter", page: 1, pageSize: 200 }, signal),
        [],
        "推广员列表加载失败，请稍后重试。",
    );

    const promoters = promotersResult.data?.users ?? [];
    const assignments = result.data?.assignments ?? [];
    const total = result.data?.total ?? 0;

    async function handleDelete() {
        if (!deleteTarget || deleteBusy) return;
        setDeleteBusy(true);
        setDeleteError("");
        try {
            await deleteAdminPromotionAssignment(deleteTarget.id, freshRequestSignal());
            setNotice({ tone: "success", text: "推广归属已解除，历史带货项目与视频不受影响。" });
            setDeleteTarget(null);
            result.reload();
        } catch (caught) {
            setDeleteError(adminErrorMessage(caught, "解除推广归属失败，请稍后重试。"));
        } finally {
            setDeleteBusy(false);
        }
    }

    if (result.forbidden) {
        return (
            <AdminPage title="推广归属分配" description="将带货商品分配给推广员账号，推广员仅能查看自己的推广商品与关联数据。">
                <AdminForbidden description="当前账号不具备平台运营管理员权限，无法管理推广归属。" />
            </AdminPage>
        );
    }

    const columns: Array<AdminColumn<AdminPromotionAssignment>> = [
        {
            key: "promoter",
            header: "推广员",
            cell: (row) => (
                <div className="min-w-[130px]">
                    <p className="font-medium leading-[22px] text-foreground">{row.promoterName || "未知账号"}</p>
                    <p className="font-mono text-[12px]/[20px] text-muted-foreground">{row.promoterUserId}</p>
                </div>
            ),
        },
        {
            key: "product",
            header: "推广商品",
            cell: (row) => (
                <div className="min-w-[180px] max-w-[320px]">
                    <p className="font-medium leading-[22px] text-foreground [overflow-wrap:anywhere]">{row.productTitle}</p>
                    <p className="mt-0.5 text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        商品 ID：{row.productId}
                        {row.shopName ? ` · ${row.shopName}` : ""}
                    </p>
                </div>
            ),
        },
        {
            key: "price",
            header: "售价",
            align: "right",
            cell: (row) => <span className="whitespace-nowrap tabular-nums">{formatPrice(row.salePrice)}</span>,
        },
        {
            key: "note",
            header: "备注",
            cell: (row) => (
                <span className="block max-w-[220px] text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                    {row.note || "—"}
                </span>
            ),
        },
        {
            key: "createdAt",
            header: "分配时间",
            cell: (row) => <span className="whitespace-nowrap tabular-nums text-muted-foreground">{formatDateTime(row.createdAt)}</span>,
        },
        {
            key: "actions",
            header: "操作",
            align: "right",
            cell: (row) => (
                <Button
                    size="small"
                    danger
                    icon={<Trash2 className="size-3.5" />}
                    onClick={() => {
                        setDeleteError("");
                        setDeleteTarget(row);
                    }}
                >
                    解除归属
                </Button>
            ),
        },
    ];

    return (
        <AdminPage
            title="推广归属分配"
            description="把带货商品绑定到推广员账号。推广员只能查看分配给自己的商品，以及本人项目中的关联视频生成数。"
            actions={
                <Button type="primary" icon={<Plus className="size-4" />} onClick={() => setCreateOpen(true)}>
                    分配推广归属
                </Button>
            }
        >
            <AdminNotice notice={notice} onClose={() => setNotice(null)} />
            <AdminSection title="归属列表" description={`共 ${total} 条推广归属。线索、订单与 GMV 归因需等待电商回调接入后统计。`}>
                <div className="flex flex-wrap items-center gap-2">
                    <Input
                        value={queryDraft}
                        onChange={(event) => setQueryDraft(event.target.value)}
                        allowClear
                        prefix={<Search className="size-4 text-muted-foreground" aria-hidden />}
                        placeholder="搜索商品名称 / 商品 ID / 店铺"
                        aria-label="搜索推广归属"
                        className="w-full sm:w-[280px]"
                    />
                    <Select
                        value={promoterFilter || "all"}
                        aria-label="推广员筛选"
                        className="w-[200px]"
                        options={[
                            { value: "all", label: "全部推广员" },
                            ...promoters.map((account) => ({ value: account.id, label: account.username })),
                        ]}
                        onChange={(value) => {
                            setPromoterFilter(value === "all" ? "" : String(value));
                            setPage(1);
                        }}
                    />
                    <Button
                        icon={<RotateCw className={result.loading ? "size-4 animate-spin" : "size-4"} />}
                        onClick={result.reload}
                        disabled={result.loading}
                    >
                        刷新
                    </Button>
                </div>
                {result.error && assignments.length > 0 ? (
                    <p role="alert" className="mt-3 text-[var(--fs-caption)] text-status-error">{result.error}</p>
                ) : null}
                <div className="mt-3">
                    <AdminTable
                        caption="推广归属列表"
                        columns={columns}
                        rows={assignments}
                        rowKey={(row) => row.id}
                        loading={result.initialLoading}
                        error={assignments.length === 0 ? result.error : ""}
                        emptyTitle="暂无推广归属"
                        emptyDescription="点击右上角「分配推广归属」为推广员绑定带货商品。"
                    />
                </div>
                <AdminPagination
                    page={page}
                    pageSize={pageSize}
                    total={total}
                    label="推广归属分页"
                    onChange={(nextPage, nextPageSize) => {
                        setPage(nextPageSize === pageSize ? nextPage : 1);
                        setPageSize(nextPageSize);
                    }}
                />
            </AdminSection>

            <CreateAssignmentDialog
                open={createOpen}
                promoters={promoters}
                promotersLoading={promotersResult.loading}
                onClose={() => setCreateOpen(false)}
                onCreated={(nextNotice) => {
                    setNotice(nextNotice);
                    result.reload();
                }}
            />
            <AdminModal
                open={Boolean(deleteTarget)}
                title="解除推广归属"
                onClose={() => {
                    if (!deleteBusy) setDeleteTarget(null);
                }}
                onConfirm={() => void handleDelete()}
                confirmText="确认解除"
                danger
                busy={deleteBusy}
                width={440}
            >
                {deleteTarget ? (
                    <p className="text-[var(--fs-body)] leading-[22px] text-foreground">
                        确认解除推广员对「{deleteTarget.productTitle}」的归属？解除后推广员不再看到该商品，历史带货项目与已生成视频不受影响。
                    </p>
                ) : null}
                {deleteError ? <p role="alert" className="text-[var(--fs-caption)] text-status-error">{deleteError}</p> : null}
            </AdminModal>
            {promotersResult.error ? (
                <p className="text-[var(--fs-caption)] text-status-error" role="status">
                    <Loader2 className="mr-1 inline size-3" aria-hidden />
                    {promotersResult.error}
                </p>
            ) : null}
        </AdminPage>
    );
}

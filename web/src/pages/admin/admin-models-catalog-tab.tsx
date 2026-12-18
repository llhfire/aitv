import { Button, Checkbox, Input, Select } from "antd";
import { DownloadCloud, Edit3, Plus, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";

import { Switch } from "@/components/ui/base/switch";
import { Callout } from "@/components/ui/product/callout";
import type {
    AdminCatalogModel,
    AdminCatalogModelSavePayload,
    AdminModelChannel,
} from "@/services/api/creative-admin";
import {
    deleteAdminCatalogModel,
    probeAdminChannel,
    saveAdminCatalogModel,
} from "@/services/api/creative-admin";

import { AdminConfirmDialog } from "./admin-dialogs";
import {
    AdminField,
    AdminModal,
    AdminStatusBadge,
    AdminTable,
    freshRequestSignal,
    type AdminColumn,
    type AdminNoticePayload,
} from "./admin-shared";
import {
    ADMIN_CAPABILITY_LABELS,
    adminErrorMessage,
    formatCapability,
    formatDateTime,
    formatMultiplierBps,
    formatYuanFromFen,
} from "./admin-utils";

const CAPABILITY_OPTIONS = ["text", "vision", "image", "video", "audio", "asr"].map((value) => ({
    value,
    label: ADMIN_CAPABILITY_LABELS[value] ?? value,
}));

const MODEL_ID_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._:/-]{0,159}$/;

function catalogPayload(model: AdminCatalogModel, enabled = model.enabled): AdminCatalogModelSavePayload {
    return {
        id: model.id,
        channelId: model.channelId,
        modelId: model.modelId,
        displayName: model.displayName,
        capability: model.capability,
        enabled,
        sortOrder: model.sortOrder,
        costFen: model.costFen,
        priceMultiplierBps: model.priceMultiplierBps,
        creditsHint: model.creditsHint,
        tags: model.tags,
        verified: model.verified,
    };
}

function channelNameOf(channelId: string, channels: AdminModelChannel[]): string {
    return channels.find((channel) => channel.id === channelId)?.name ?? channelId ?? "—";
}

export function ModelCatalogTable({
    models,
    channels,
    busyId = null,
    onToggle,
    onEdit,
    onDelete,
}: {
    models: AdminCatalogModel[];
    channels: AdminModelChannel[];
    busyId?: string | null;
    onToggle?: (model: AdminCatalogModel, next: boolean) => void;
    onEdit?: (model: AdminCatalogModel) => void;
    onDelete?: (model: AdminCatalogModel) => void;
}) {
    const columns: Array<AdminColumn<AdminCatalogModel>> = [
        {
            key: "model",
            header: "模型",
            cell: (model) => (
                <div className="min-w-[150px]">
                    <p className="text-[var(--fs-caption)] font-medium leading-[18px] text-foreground [overflow-wrap:anywhere]">
                        {model.displayName || model.modelId}
                    </p>
                    <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {model.modelId}
                    </p>
                    {model.tags.length > 0 ? (
                        <p className="mt-0.5 text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                            {model.tags.join(" · ")}
                        </p>
                    ) : null}
                </div>
            ),
        },
        {
            key: "channel",
            header: "所属渠道",
            cell: (model) => (
                <div className="min-w-[110px]">
                    <p className="text-[var(--fs-caption)] leading-[18px] text-foreground [overflow-wrap:anywhere]">
                        {model.channelName || channelNameOf(model.channelId, channels)}
                    </p>
                    <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {model.channelId}
                    </p>
                </div>
            ),
        },
        {
            key: "capability",
            header: "能力类型",
            cell: (model) => <AdminStatusBadge tone="info">{formatCapability(model.capability)}</AdminStatusBadge>,
        },
        {
            key: "pricing",
            header: "估算成本 / 倍率",
            cell: (model) => (
                <div className="whitespace-nowrap text-[var(--fs-caption)] leading-[18px] text-foreground">
                    <p className="tabular-nums">
                        {formatYuanFromFen(model.costFen)}
                        <span className="ml-1 font-normal text-muted-foreground">({model.costFen} 分)</span>
                    </p>
                    <p className="tabular-nums text-muted-foreground">
                        倍率 {formatMultiplierBps(model.priceMultiplierBps)} · 参考 {model.creditsHint} 积分
                    </p>
                </div>
            ),
        },
        {
            key: "shelf",
            header: "前台上下架",
            cell: (model) => (
                <div className="flex items-center gap-2">
                    <Switch
                        checked={model.enabled}
                        loading={busyId === model.id}
                        disabled={Boolean(busyId) && busyId !== model.id}
                        onChange={(next) => onToggle?.(model, next)}
                        aria-label={`${model.enabled ? "下架" : "上架"}模型 ${model.displayName || model.modelId}`}
                    />
                    <span className="whitespace-nowrap text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                        {model.enabled ? "已上架" : "已下架"}
                    </span>
                </div>
            ),
        },
        {
            key: "verified",
            header: "验证状态",
            cell: (model) => (
                <AdminStatusBadge tone={model.verified ? "success" : "neutral"}>
                    {model.verified ? "已验证" : "未验证"}
                </AdminStatusBadge>
            ),
        },
        {
            key: "sort",
            header: "排序 / 更新",
            cell: (model) => (
                <div className="whitespace-nowrap text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    <p className="tabular-nums">排序 {model.sortOrder}</p>
                    <p className="tabular-nums">{formatDateTime(model.updatedAt)}</p>
                </div>
            ),
        },
        {
            key: "actions",
            header: "操作",
            align: "right",
            cell: (model) => (
                <div className="flex flex-wrap justify-end gap-1.5">
                    <Button size="small" icon={<Edit3 className="size-3.5" />} disabled={Boolean(busyId)} onClick={() => onEdit?.(model)}>
                        编辑
                    </Button>
                    <Button
                        size="small"
                        danger
                        icon={<Trash2 className="size-3.5" />}
                        disabled={Boolean(busyId)}
                        onClick={() => onDelete?.(model)}
                    >
                        删除
                    </Button>
                </div>
            ),
        },
    ];
    return (
        <AdminTable
            caption="平台模型池列表"
            columns={columns}
            rows={models}
            rowKey={(model) => model.id}
            emptyTitle="平台模型池为空"
            emptyDescription="可手动新增模型，或从上游渠道拉取模型目录后勾选导入。"
        />
    );
}

function CatalogModelDialog({
    open,
    initial,
    channels,
    onClose,
    onSaved,
}: {
    open: boolean;
    initial: AdminCatalogModel | null;
    channels: AdminModelChannel[];
    onClose: () => void;
    onSaved: (model: AdminCatalogModel) => void;
}) {
    const [channelId, setChannelId] = useState("");
    const [modelId, setModelId] = useState("");
    const [displayName, setDisplayName] = useState("");
    const [capability, setCapability] = useState("text");
    const [enabled, setEnabled] = useState(false);
    const [sortOrder, setSortOrder] = useState("0");
    const [costFen, setCostFen] = useState("0");
    const [priceMultiplier, setPriceMultiplier] = useState("1");
    const [creditsHint, setCreditsHint] = useState("0");
    const [tagsText, setTagsText] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [fieldError, setFieldError] = useState("");
    const [modelIdError, setModelIdError] = useState("");

    useEffect(() => {
        if (!open) return;
        setChannelId(initial?.channelId ?? channels[0]?.id ?? "");
        setModelId(initial?.modelId ?? "");
        setDisplayName(initial?.displayName ?? "");
        setCapability(initial?.capability ?? "text");
        setEnabled(initial?.enabled ?? false);
        setSortOrder(String(initial?.sortOrder ?? 0));
        setCostFen(String(initial?.costFen ?? 0));
        setPriceMultiplier(
            initial ? String(initial.priceMultiplierBps / 10000) : "1",
        );
        setCreditsHint(String(initial?.creditsHint ?? 0));
        setTagsText((initial?.tags ?? []).join(", "));
        setBusy(false);
        setError("");
        setFieldError("");
        setModelIdError("");
    }, [open, initial, channels]);

    async function handleSave() {
        if (busy) return;
        setError("");
        setFieldError("");
        setModelIdError("");
        const trimmedModelId = modelId.trim();
        if (!channelId) {
            setFieldError("请先选择所属渠道；若渠道池为空请先在「上游渠道池」新增渠道。");
            return;
        }
        if (!MODEL_ID_PATTERN.test(trimmedModelId)) {
            setModelIdError("模型 ID 需以字母或数字开头，只能包含字母、数字及 . _ : / -，最长 160 字符。");
            return;
        }
        const trimmedDisplayName = displayName.trim();
        if (trimmedDisplayName.length > 120) {
            setError("展示名称不能超过 120 个字符。");
            return;
        }
        const sortValue = Number(sortOrder);
        if (!/^-?\d+$/.test(sortOrder.trim()) || sortValue < -100000 || sortValue > 100000) {
            setError("排序值必须为 -100000 到 100000 的整数。");
            return;
        }
        const costValue = Number(costFen);
        if (!/^\d+$/.test(costFen.trim()) || !Number.isFinite(costValue) || costValue < 0) {
            setError("估算成本必须为大于等于 0 的整数（单位：分）。");
            return;
        }
        const multiplierValue = Number(priceMultiplier);
        if (!Number.isFinite(multiplierValue) || multiplierValue <= 0 || multiplierValue > 10) {
            setError("价格倍率必须大于 0 且不超过 10。");
            return;
        }
        const multiplierBps = Math.round(multiplierValue * 10000);
        if (multiplierBps < 1 || multiplierBps > 100000) {
            setError("价格倍率精度过高或超出范围（0.0001–10）。");
            return;
        }
        const creditsValue = Number(creditsHint);
        if (!/^\d+$/.test(creditsHint.trim()) || !Number.isFinite(creditsValue) || creditsValue < 0) {
            setError("参考积分必须为大于等于 0 的整数。");
            return;
        }
        const tags = tagsText
            .split(/[,，]/)
            .map((tag) => tag.trim())
            .filter(Boolean);
        if (tags.length > 16) {
            setError("标签数量不能超过 16 个。");
            return;
        }
        if (tags.some((tag) => tag.length > 32)) {
            setError("单个标签不能超过 32 个字符。");
            return;
        }
        const payload: AdminCatalogModelSavePayload = {
            id: initial?.id,
            channelId,
            modelId: trimmedModelId,
            displayName: trimmedDisplayName || trimmedModelId,
            capability,
            enabled,
            sortOrder: sortValue,
            costFen: costValue,
            priceMultiplierBps: multiplierBps,
            creditsHint: creditsValue,
            tags,
            verified: initial?.verified ?? false,
        };
        setBusy(true);
        try {
            const saved = await saveAdminCatalogModel(payload, freshRequestSignal());
            onSaved(saved);
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "保存模型失败，请核对后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={open}
            title={initial ? `编辑模型：${initial.displayName || initial.modelId}` : "新增平台模型"}
            onClose={onClose}
            onConfirm={() => void handleSave()}
            confirmText={initial ? "保存模型配置" : "创建模型"}
            busy={busy}
            width={580}
        >
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <AdminField label="所属上游渠道" htmlFor="admin-catalog-channel" error={channels.length === 0 ? "尚无可用渠道" : undefined}>
                    <Select
                        id="admin-catalog-channel"
                        value={channelId || undefined}
                        onChange={setChannelId}
                        placeholder="选择渠道"
                        aria-label="所属上游渠道"
                        options={channels.map((channel) => ({
                            value: channel.id,
                            label: `${channel.name}（${channel.hasKey ? "已配密钥" : "缺少密钥"}）`,
                        }))}
                        className="w-full"
                    />
                </AdminField>
                <AdminField label="能力类型" htmlFor="admin-catalog-capability">
                    <Select
                        id="admin-catalog-capability"
                        value={capability}
                        onChange={setCapability}
                        aria-label="能力类型"
                        options={CAPABILITY_OPTIONS}
                        className="w-full"
                    />
                </AdminField>
            </div>
            <AdminField label="模型 ID" htmlFor="admin-catalog-model-id" error={modelIdError}>
                <Input
                    id="admin-catalog-model-id"
                    value={modelId}
                    onChange={(event) => setModelId(event.target.value)}
                    maxLength={160}
                    placeholder="例如：doubao-seedance-2-5-flash"
                    aria-label="模型 ID"
                    status={modelIdError ? "error" : undefined}
                />
            </AdminField>
            <AdminField label="展示名称" htmlFor="admin-catalog-display-name">
                <Input
                    id="admin-catalog-display-name"
                    value={displayName}
                    onChange={(event) => setDisplayName(event.target.value)}
                    maxLength={120}
                    placeholder="留空则使用模型 ID"
                    aria-label="展示名称"
                />
            </AdminField>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <AdminField label="估算成本（分）" htmlFor="admin-catalog-cost">
                    <Input
                        id="admin-catalog-cost"
                        type="number"
                        min={0}
                        value={costFen}
                        onChange={(event) => setCostFen(event.target.value)}
                        aria-label="估算成本（分）"
                    />
                </AdminField>
                <AdminField label="价格倍率（×）" htmlFor="admin-catalog-multiplier" hint="1 表示不加价，最高 10 倍。">
                    <Input
                        id="admin-catalog-multiplier"
                        type="number"
                        min={0.0001}
                        max={10}
                        step={0.01}
                        value={priceMultiplier}
                        onChange={(event) => setPriceMultiplier(event.target.value)}
                        aria-label="价格倍率"
                    />
                </AdminField>
                <AdminField label="参考积分" htmlFor="admin-catalog-credits">
                    <Input
                        id="admin-catalog-credits"
                        type="number"
                        min={0}
                        value={creditsHint}
                        onChange={(event) => setCreditsHint(event.target.value)}
                        aria-label="参考积分"
                    />
                </AdminField>
                <AdminField label="排序值" htmlFor="admin-catalog-sort">
                    <Input
                        id="admin-catalog-sort"
                        type="number"
                        value={sortOrder}
                        onChange={(event) => setSortOrder(event.target.value)}
                        aria-label="排序值"
                    />
                </AdminField>
            </div>
            <AdminField label="标签" htmlFor="admin-catalog-tags" hint="用逗号分隔，最多 16 个，每个不超过 32 字符。">
                <Input
                    id="admin-catalog-tags"
                    value={tagsText}
                    onChange={(event) => setTagsText(event.target.value)}
                    placeholder="例如：视频, 快速, 推荐"
                    aria-label="模型标签"
                />
            </AdminField>
            <AdminField label="前台上下架">
                <div className="flex min-h-9 items-center gap-2">
                    <Switch checked={enabled} onChange={setEnabled} aria-label="前台上下架状态" />
                    <span className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                        {enabled ? "已上架（前台用户端可选择）" : "已下架（仅后台可见）"}
                    </span>
                </div>
            </AdminField>
            {fieldError ? <Callout tone="error">{fieldError}</Callout> : null}
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

type ImportRow = {
    modelId: string;
    capability: string;
    checked: boolean;
    existing: boolean;
};

function ImportFromChannelDialog({
    open,
    channels,
    catalog,
    onClose,
    onImported,
    reload,
}: {
    open: boolean;
    channels: AdminModelChannel[];
    catalog: AdminCatalogModel[];
    onClose: () => void;
    onImported: (count: number, channelName: string) => void;
    reload: () => void;
}) {
    const [channelId, setChannelId] = useState("");
    const [probing, setProbing] = useState(false);
    const [rows, setRows] = useState<ImportRow[]>([]);
    const [probed, setProbed] = useState(false);
    const [importing, setImporting] = useState(false);
    const [error, setError] = useState("");
    const [probeError, setProbeError] = useState("");

    useEffect(() => {
        if (!open) return;
        setChannelId("");
        setProbing(false);
        setRows([]);
        setProbed(false);
        setImporting(false);
        setError("");
        setProbeError("");
    }, [open]);

    async function handleProbe() {
        if (probing) return;
        setError("");
        setProbeError("");
        if (!channelId) {
            setProbeError("请先选择要拉取目录的上游渠道。");
            return;
        }
        setProbing(true);
        try {
            const result = await probeAdminChannel(channelId, freshRequestSignal());
            const models = result.models ?? [];
            const existingIds = new Set(
                catalog.filter((item) => item.channelId === channelId).map((item) => item.modelId),
            );
            setRows(
                models.map((modelId) => {
                    const existing = existingIds.has(modelId);
                    return {
                        modelId,
                        capability: "text",
                        checked: !existing,
                        existing,
                    };
                }),
            );
            setProbed(true);
        } catch (caught) {
            setRows([]);
            setProbed(false);
            setProbeError(adminErrorMessage(caught, "拉取渠道模型目录失败，请检查渠道配置。"));
        } finally {
            setProbing(false);
        }
    }

    async function handleImport() {
        if (importing) return;
        setError("");
        const selected = rows.filter((row) => row.checked && !row.existing);
        if (selected.length === 0) {
            setError("请至少勾选一个尚未导入的模型。");
            return;
        }
        const channelName = channelNameOf(channelId, channels);
        setImporting(true);
        let importedCount = 0;
        try {
            for (const row of selected) {
                await saveAdminCatalogModel(
                    {
                        channelId,
                        modelId: row.modelId,
                        displayName: row.modelId,
                        capability: row.capability,
                        enabled: false,
                        sortOrder: 0,
                        costFen: 0,
                        priceMultiplierBps: 10000,
                        creditsHint: 0,
                        tags: [],
                        verified: false,
                    },
                    freshRequestSignal(),
                );
                importedCount++;
            }
            onImported(importedCount, channelName);
            onClose();
            reload();
        } catch (caught) {
            setError(adminErrorMessage(caught, "导入模型目录失败，请稍后重试。"));
            if (importedCount > 0) reload();
        } finally {
            setImporting(false);
        }
    }

    const selectableCount = rows.filter((row) => row.checked && !row.existing).length;

    return (
        <AdminModal
            open={open}
            title="从渠道拉取目录并导入"
            onClose={onClose}
            onConfirm={() => void handleImport()}
            confirmText={selectableCount > 0 ? `导入所选模型（${selectableCount}）` : "导入所选模型"}
            busy={importing}
            width={620}
        >
            <Callout tone="info">
                先拉取上游渠道模型目录，再勾选要导入到平台模型池的模型；导入后默认未上架，请完善成本、价格倍率与能力类型后再上架。
            </Callout>
            <AdminField label="选择上游渠道" htmlFor="admin-import-channel">
                <div className="flex flex-wrap gap-2">
                    <Select
                        id="admin-import-channel"
                        value={channelId || undefined}
                        onChange={(value) => {
                            setChannelId(value);
                            setRows([]);
                            setProbed(false);
                            setError("");
                            setProbeError("");
                        }}
                        placeholder="选择要拉取目录的渠道"
                        aria-label="导入渠道"
                        options={channels.map((channel) => ({
                            value: channel.id,
                            label: `${channel.name}（${channel.hasKey ? "已配密钥" : "缺少密钥"}）`,
                        }))}
                        className="min-w-[220px] flex-1"
                    />
                    <Button loading={probing} onClick={() => void handleProbe()} icon={<DownloadCloud className="size-4" />}>
                        拉取模型目录
                    </Button>
                </div>
            </AdminField>
            {channels.length === 0 ? (
                <Callout tone="warning">尚未配置任何上游渠道，请先到「上游渠道池」新增渠道并配置密钥。</Callout>
            ) : null}
            {probeError ? <Callout tone="error">{probeError}</Callout> : null}
            {probed && rows.length === 0 ? (
                <Callout tone="warning">接口未返回任何模型，请核对渠道协议、Base URL 与 API Key。</Callout>
            ) : null}
            {rows.length > 0 ? (
                <div className="flex max-h-72 flex-col gap-2 overflow-y-auto rounded-lg border border-border bg-surface-secondary p-2">
                    {rows.map((row, index) => (
                        <div key={row.modelId} className="flex flex-wrap items-center gap-2 rounded-md bg-surface px-2.5 py-2">
                            <Checkbox
                                checked={row.checked}
                                disabled={row.existing || importing}
                                onChange={(event) => {
                                    const checked = event.target.checked;
                                    setRows((current) =>
                                        current.map((item, itemIndex) => (itemIndex === index ? { ...item, checked } : item)),
                                    );
                                }}
                                aria-label={`选择模型 ${row.modelId}`}
                            />
                            <span className="min-w-0 flex-1 font-mono text-[var(--fs-caption)] leading-[18px] text-foreground [overflow-wrap:anywhere]">
                                {row.modelId}
                            </span>
                            {row.existing ? (
                                <AdminStatusBadge tone="neutral">已存在</AdminStatusBadge>
                            ) : (
                                <Select
                                    size="small"
                                    value={row.capability}
                                    disabled={importing}
                                    onChange={(value) =>
                                        setRows((current) =>
                                            current.map((item, itemIndex) =>
                                                itemIndex === index ? { ...item, capability: value } : item,
                                            ),
                                        )
                                    }
                                    aria-label={`模型 ${row.modelId} 能力类型`}
                                    options={CAPABILITY_OPTIONS}
                                    className="w-[110px]"
                                />
                            )}
                        </div>
                    ))}
                </div>
            ) : null}
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

export function CatalogTab({
    catalog,
    channels,
    reload,
    setNotice,
}: {
    catalog: AdminCatalogModel[];
    channels: AdminModelChannel[];
    reload: () => void;
    setNotice: (notice: AdminNoticePayload | null) => void;
}) {
    const [editing, setEditing] = useState<AdminCatalogModel | null>(null);
    const [dialogOpen, setDialogOpen] = useState(false);
    const [importOpen, setImportOpen] = useState(false);
    const [busyId, setBusyId] = useState<string | null>(null);
    const [deleteTarget, setDeleteTarget] = useState<AdminCatalogModel | null>(null);

    async function handleToggle(model: AdminCatalogModel, next: boolean) {
        if (busyId) return;
        setBusyId(model.id);
        try {
            await saveAdminCatalogModel(catalogPayload(model, next), freshRequestSignal());
            setNotice({
                tone: "success",
                text: `模型「${model.displayName || model.modelId}」已${next ? "上架" : "下架"}。`,
            });
            reload();
        } catch (caught) {
            setNotice({ tone: "error", text: adminErrorMessage(caught, "更新模型上下架状态失败，请稍后重试。") });
        } finally {
            setBusyId(null);
        }
    }

    return (
        <div className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    共 {catalog.length} 个平台模型，其中已上架 {catalog.filter((model) => model.enabled).length} 个；前台用户端仅可见已上架且渠道启用的模型。
                </p>
                <div className="flex flex-wrap items-center gap-2">
                    <Button icon={<DownloadCloud className="size-4" />} onClick={() => setImportOpen(true)}>
                        从渠道拉取目录
                    </Button>
                    <Button
                        type="primary"
                        icon={<Plus className="size-4" />}
                        onClick={() => {
                            setEditing(null);
                            setDialogOpen(true);
                        }}
                    >
                        新增模型
                    </Button>
                </div>
            </div>

            <ModelCatalogTable
                models={catalog}
                channels={channels}
                busyId={busyId}
                onToggle={(model, next) => void handleToggle(model, next)}
                onEdit={(model) => {
                    setEditing(model);
                    setDialogOpen(true);
                }}
                onDelete={setDeleteTarget}
            />

            <CatalogModelDialog
                open={dialogOpen}
                initial={editing}
                channels={channels}
                onClose={() => setDialogOpen(false)}
                onSaved={(model) => {
                    setNotice({ tone: "success", text: `模型「${model.displayName || model.modelId}」已保存。` });
                    reload();
                }}
            />

            <ImportFromChannelDialog
                open={importOpen}
                channels={channels}
                catalog={catalog}
                onClose={() => setImportOpen(false)}
                onImported={(count, channelName) =>
                    setNotice({ tone: "success", text: `已从渠道「${channelName}」导入 ${count} 个模型，默认处于已下架状态。` })
                }
                reload={reload}
            />

            <AdminConfirmDialog
                open={Boolean(deleteTarget)}
                title="删除平台模型"
                danger
                confirmText="确认删除模型"
                description={
                    deleteTarget
                        ? `确认删除模型「${deleteTarget.displayName || deleteTarget.modelId}」？删除后前台将不再展示；已绑定该模型的业务阶段需重新绑定。`
                        : undefined
                }
                onClose={() => setDeleteTarget(null)}
                onConfirm={async () => {
                    if (!deleteTarget) return;
                    const target = deleteTarget;
                    await deleteAdminCatalogModel(target.id, freshRequestSignal());
                    setNotice({ tone: "success", text: `模型「${target.displayName || target.modelId}」已删除。` });
                    setDeleteTarget(null);
                    reload();
                }}
            />
        </div>
    );
}

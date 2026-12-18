import { Button, Input, Select } from "antd";
import { Edit3, FolderSearch, Plus, Trash2 } from "lucide-react";
import { useEffect, useState } from "react";

import { Switch } from "@/components/ui/base/switch";
import { Callout } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import type {
    AdminChannelSavePayload,
    AdminModelChannel,
} from "@/services/api/creative-admin";
import {
    deleteAdminChannel,
    probeAdminChannel,
    saveAdminChannel,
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
    ADMIN_CHANNEL_PROTOCOL_OPTIONS,
    adminErrorMessage,
    formatDateTime,
} from "./admin-utils";

function protocolLabel(protocol: string): string {
    return ADMIN_CHANNEL_PROTOCOL_OPTIONS.find((item) => item.value === protocol)?.label ?? protocol;
}

function channelPayload(channel: AdminModelChannel, enabled = channel.enabled): AdminChannelSavePayload {
    return {
        id: channel.id,
        name: channel.name,
        protocol: channel.protocol,
        baseUrl: channel.baseUrl,
        maxConcurrency: channel.maxConcurrency,
        timeoutSec: channel.timeoutSec,
        enabled,
    };
}

export function ChannelsTable({
    channels,
    busyId = null,
    onToggle,
    onEdit,
    onProbe,
    onDelete,
}: {
    channels: AdminModelChannel[];
    busyId?: string | null;
    onToggle?: (channel: AdminModelChannel, next: boolean) => void;
    onEdit?: (channel: AdminModelChannel) => void;
    onProbe?: (channel: AdminModelChannel) => void;
    onDelete?: (channel: AdminModelChannel) => void;
}) {
    const columns: Array<AdminColumn<AdminModelChannel>> = [
        {
            key: "name",
            header: "渠道名称",
            cell: (channel) => (
                <div className="min-w-[130px]">
                    <p className="text-[var(--fs-caption)] font-medium leading-[18px] text-foreground [overflow-wrap:anywhere]">
                        {channel.name}
                    </p>
                    <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {channel.id}
                    </p>
                </div>
            ),
        },
        {
            key: "protocol",
            header: "协议 / Base URL",
            cell: (channel) => (
                <div className="min-w-[180px]">
                    <p className="text-[var(--fs-caption)] leading-[18px] text-foreground">{protocolLabel(channel.protocol)}</p>
                    <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {channel.baseUrl || "—"}
                    </p>
                </div>
            ),
        },
        {
            key: "key",
            header: "密钥（脱敏）",
            cell: (channel) => (
                <div className="min-w-[110px]">
                    <AdminStatusBadge tone={channel.hasKey ? "success" : "error"}>
                        {channel.hasKey ? "已配置" : "缺少密钥"}
                    </AdminStatusBadge>
                    <p className="mt-1 font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                        {channel.keyPreview || "—"}
                    </p>
                </div>
            ),
        },
        {
            key: "limits",
            header: "并发 / 超时",
            cell: (channel) => (
                <div className="whitespace-nowrap text-[var(--fs-caption)] leading-[18px] tabular-nums text-foreground">
                    <p>并发 {channel.maxConcurrency}</p>
                    <p className="text-muted-foreground">超时 {channel.timeoutSec} 秒</p>
                </div>
            ),
        },
        {
            key: "enabled",
            header: "启用状态",
            cell: (channel) => (
                <div className="flex items-center gap-2">
                    <Switch
                        checked={channel.enabled}
                        loading={busyId === channel.id}
                        disabled={Boolean(busyId) && busyId !== channel.id}
                        onChange={(next) => onToggle?.(channel, next)}
                        aria-label={`${channel.enabled ? "停用" : "启用"}渠道 ${channel.name}`}
                    />
                    <span className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                        {channel.enabled ? "已启用" : "已停用"}
                    </span>
                </div>
            ),
        },
        {
            key: "updatedAt",
            header: "最近更新",
            cell: (channel) => (
                <span className="whitespace-nowrap tabular-nums text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    {formatDateTime(channel.updatedAt)}
                </span>
            ),
        },
        {
            key: "actions",
            header: "操作",
            align: "right",
            cell: (channel) => (
                <div className="flex flex-wrap justify-end gap-1.5">
                    <Button size="small" icon={<FolderSearch className="size-3.5" />} disabled={Boolean(busyId)} onClick={() => onProbe?.(channel)}>
                        拉取目录
                    </Button>
                    <Button size="small" icon={<Edit3 className="size-3.5" />} disabled={Boolean(busyId)} onClick={() => onEdit?.(channel)}>
                        编辑
                    </Button>
                    <Button
                        size="small"
                        danger
                        icon={<Trash2 className="size-3.5" />}
                        disabled={Boolean(busyId)}
                        onClick={() => onDelete?.(channel)}
                    >
                        删除
                    </Button>
                </div>
            ),
        },
    ];
    return (
        <AdminTable
            caption="上游渠道池列表"
            columns={columns}
            rows={channels}
            rowKey={(channel) => channel.id}
            emptyTitle="尚未配置上游渠道"
            emptyDescription="新增一个官方上游渠道并填写加密密钥后，即可拉取模型目录并上架到平台模型池。"
        />
    );
}

function ChannelEditDialog({
    open,
    initial,
    onClose,
    onSaved,
}: {
    open: boolean;
    initial: AdminModelChannel | null;
    onClose: () => void;
    onSaved: (channel: AdminModelChannel) => void;
}) {
    const [name, setName] = useState("");
    const [protocol, setProtocol] = useState("openai-compatible");
    const [baseUrl, setBaseUrl] = useState("");
    const [apiKey, setApiKey] = useState("");
    const [maxConcurrency, setMaxConcurrency] = useState("5");
    const [timeoutSec, setTimeoutSec] = useState("60");
    const [enabled, setEnabled] = useState(true);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [fieldError, setFieldError] = useState("");
    const [keyError, setKeyError] = useState("");

    useEffect(() => {
        if (!open) return;
        setName(initial?.name ?? "");
        setProtocol(initial?.protocol ?? "openai-compatible");
        setBaseUrl(initial?.baseUrl ?? "");
        setApiKey("");
        setMaxConcurrency(String(initial?.maxConcurrency ?? 5));
        setTimeoutSec(String(initial?.timeoutSec ?? 60));
        setEnabled(initial?.enabled ?? true);
        setBusy(false);
        setError("");
        setFieldError("");
        setKeyError("");
    }, [open, initial]);

    async function handleSave() {
        if (busy) return;
        setError("");
        setFieldError("");
        setKeyError("");
        const trimmedName = name.trim();
        const trimmedUrl = baseUrl.trim();
        const trimmedKey = apiKey.trim();
        if (!trimmedName) {
            setFieldError("请填写渠道名称。");
            return;
        }
        if (!trimmedUrl) {
            setFieldError("请填写 Base URL。");
            return;
        }
        const concurrency = Number(maxConcurrency);
        if (!/^\d+$/.test(maxConcurrency.trim()) || concurrency < 1 || concurrency > 100) {
            setError("最大并发必须为 1–100 的整数。");
            return;
        }
        const timeout = Number(timeoutSec);
        if (!/^\d+$/.test(timeoutSec.trim()) || timeout < 5 || timeout > 600) {
            setError("超时时间必须为 5–600 秒的整数。");
            return;
        }
        if (initial) {
            if (!trimmedKey && trimmedUrl !== initial.baseUrl) {
                setKeyError("修改 Base URL 时必须重新填写 API Key。");
                return;
            }
        } else if (!trimmedKey) {
            setKeyError("新建渠道必须填写 API Key。");
            return;
        }
        const payload: AdminChannelSavePayload = {
            id: initial?.id,
            name: trimmedName,
            protocol,
            baseUrl: trimmedUrl,
            apiKey: trimmedKey || undefined,
            maxConcurrency: concurrency,
            timeoutSec: timeout,
            enabled,
        };
        setBusy(true);
        try {
            const saved = await saveAdminChannel(payload, freshRequestSignal());
            onSaved(saved);
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "保存渠道失败，请核对配置后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={open}
            title={initial ? `编辑渠道：${initial.name}` : "新增上游渠道"}
            onClose={onClose}
            onConfirm={() => void handleSave()}
            confirmText={initial ? "保存渠道配置" : "创建渠道"}
            busy={busy}
            width={560}
        >
            <Callout tone="info">
                密钥仅加密保存在服务端；浏览器与列表只接收脱敏预览。{initial ? "留空 API Key 表示沿用现有密钥（Base URL 不可同时变更）。" : ""}
            </Callout>
            <AdminField label="渠道名称" htmlFor="admin-channel-name" error={fieldError}>
                <Input
                    id="admin-channel-name"
                    value={name}
                    onChange={(event) => setName(event.target.value)}
                    maxLength={120}
                    placeholder="例如：官方主渠道"
                    aria-label="渠道名称"
                />
            </AdminField>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <AdminField label="协议类型" htmlFor="admin-channel-protocol">
                    <Select
                        id="admin-channel-protocol"
                        value={protocol}
                        onChange={setProtocol}
                        aria-label="渠道协议类型"
                        options={ADMIN_CHANNEL_PROTOCOL_OPTIONS}
                        className="w-full"
                    />
                </AdminField>
                <AdminField label="启用状态">
                    <div className="flex min-h-9 items-center gap-2">
                        <Switch checked={enabled} onChange={setEnabled} aria-label="渠道启用状态" />
                        <span className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                            {enabled ? "启用（可被前台目录与阶段引用）" : "停用"}
                        </span>
                    </div>
                </AdminField>
            </div>
            <AdminField label="Base URL" htmlFor="admin-channel-base-url">
                <Input
                    id="admin-channel-base-url"
                    value={baseUrl}
                    onChange={(event) => setBaseUrl(event.target.value)}
                    maxLength={512}
                    placeholder="https://api.example.com/v1"
                    aria-label="渠道 Base URL"
                />
            </AdminField>
            <AdminField label={initial ? "API Key（留空保持不变）" : "API Key"} htmlFor="admin-channel-key" error={keyError}>
                <Input.Password
                    id="admin-channel-key"
                    value={apiKey}
                    onChange={(event) => setApiKey(event.target.value)}
                    autoComplete="off"
                    placeholder={initial?.hasKey ? `当前：${initial.keyPreview || "已配置"}，留空保持不变` : "请输入上游渠道 API Key"}
                    aria-label="渠道 API Key"
                    status={keyError ? "error" : undefined}
                />
            </AdminField>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                <AdminField label="最大并发（1–100）" htmlFor="admin-channel-concurrency">
                    <Input
                        id="admin-channel-concurrency"
                        type="number"
                        min={1}
                        max={100}
                        value={maxConcurrency}
                        onChange={(event) => setMaxConcurrency(event.target.value)}
                        aria-label="最大并发"
                    />
                </AdminField>
                <AdminField label="超时秒数（5–600）" htmlFor="admin-channel-timeout">
                    <Input
                        id="admin-channel-timeout"
                        type="number"
                        min={5}
                        max={600}
                        value={timeoutSec}
                        onChange={(event) => setTimeoutSec(event.target.value)}
                        aria-label="超时秒数"
                    />
                </AdminField>
            </div>
            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

function ProbeResultDialog({
    channel,
    models,
    onClose,
}: {
    channel: AdminModelChannel | null;
    models: string[] | null;
    onClose: () => void;
}) {
    return (
        <AdminModal
            open={Boolean(channel) && models !== null}
            title={channel ? `渠道「${channel.name}」模型目录` : "模型目录"}
            onClose={onClose}
            confirmText="关闭"
            onConfirm={onClose}
            width={560}
        >
            {models && models.length > 0 ? (
                <>
                    <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                        共拉取到 {models.length} 个模型；可在「平台模型池」中从渠道拉取并勾选上架。
                    </p>
                    <ul className="flex max-h-72 flex-col gap-1.5 overflow-y-auto rounded-lg border border-border bg-surface-secondary p-2">
                        {models.map((model) => (
                            <li key={model} className="rounded-md bg-surface px-2.5 py-1.5 font-mono text-[var(--fs-caption)] leading-[18px] text-foreground [overflow-wrap:anywhere]">
                                {model}
                            </li>
                        ))}
                    </ul>
                </>
            ) : (
                <EmptyState
                    size="compact"
                    title="接口未返回任何模型"
                    description="请确认渠道协议类型、Base URL 与 API Key 是否正确，以及上游模型目录接口是否可用。"
                />
            )}
        </AdminModal>
    );
}

export function ChannelsTab({
    channels,
    reload,
    setNotice,
}: {
    channels: AdminModelChannel[];
    reload: () => void;
    setNotice: (notice: AdminNoticePayload | null) => void;
}) {
    const [editing, setEditing] = useState<AdminModelChannel | null>(null);
    const [dialogOpen, setDialogOpen] = useState(false);
    const [busyId, setBusyId] = useState<string | null>(null);
    const [deleteTarget, setDeleteTarget] = useState<AdminModelChannel | null>(null);
    const [probeTarget, setProbeTarget] = useState<AdminModelChannel | null>(null);
    const [probedModels, setProbedModels] = useState<string[] | null>(null);
    const [probing, setProbing] = useState(false);

    async function handleToggle(channel: AdminModelChannel, next: boolean) {
        if (busyId) return;
        setBusyId(channel.id);
        try {
            await saveAdminChannel(channelPayload(channel, next), freshRequestSignal());
            setNotice({
                tone: "success",
                text: `渠道「${channel.name}」已${next ? "启用" : "停用"}。`,
            });
            reload();
        } catch (caught) {
            setNotice({ tone: "error", text: adminErrorMessage(caught, "更新渠道状态失败，请稍后重试。") });
        } finally {
            setBusyId(null);
        }
    }

    async function handleProbe(channel: AdminModelChannel) {
        if (probing) return;
        setProbing(true);
        setProbeTarget(channel);
        setProbedModels(null);
        try {
            const result = await probeAdminChannel(channel.id, freshRequestSignal());
            setProbedModels(result.models ?? []);
        } catch (caught) {
            setProbeTarget(null);
            setProbedModels(null);
            setNotice({ tone: "error", text: adminErrorMessage(caught, "拉取渠道模型目录失败，请检查渠道配置。") });
        } finally {
            setProbing(false);
        }
    }

    return (
        <div className="flex flex-col gap-4">
            <div className="flex flex-wrap items-center justify-between gap-2">
                <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    共 {channels.length} 个上游渠道；密钥全程加密存储，列表仅展示脱敏预览。
                </p>
                <Button
                    type="primary"
                    icon={<Plus className="size-4" />}
                    onClick={() => {
                        setEditing(null);
                        setDialogOpen(true);
                    }}
                >
                    新增渠道
                </Button>
            </div>

            {probing ? <Callout tone="info">正在拉取渠道模型目录，请稍候…</Callout> : null}

            <ChannelsTable
                channels={channels}
                busyId={busyId}
                onToggle={(channel, next) => void handleToggle(channel, next)}
                onEdit={(channel) => {
                    setEditing(channel);
                    setDialogOpen(true);
                }}
                onProbe={(channel) => void handleProbe(channel)}
                onDelete={setDeleteTarget}
            />

            <ChannelEditDialog
                open={dialogOpen}
                initial={editing}
                onClose={() => setDialogOpen(false)}
                onSaved={(channel) => {
                    setNotice({ tone: "success", text: `渠道「${channel.name}」已保存。` });
                    reload();
                }}
            />

            <ProbeResultDialog
                channel={probeTarget}
                models={probedModels}
                onClose={() => {
                    setProbeTarget(null);
                    setProbedModels(null);
                }}
            />

            <AdminConfirmDialog
                open={Boolean(deleteTarget)}
                title="删除上游渠道"
                danger
                confirmText="确认删除渠道"
                description={
                    deleteTarget
                        ? `确认删除渠道「${deleteTarget.name}」（${deleteTarget.baseUrl}）？若渠道已被模型目录或阶段路由引用，服务端将拒绝删除并返回原因。`
                        : undefined
                }
                onClose={() => setDeleteTarget(null)}
                onConfirm={async () => {
                    if (!deleteTarget) return;
                    const target = deleteTarget;
                    await deleteAdminChannel(target.id, freshRequestSignal());
                    setNotice({ tone: "success", text: `渠道「${target.name}」已删除。` });
                    setDeleteTarget(null);
                    reload();
                }}
            />
        </div>
    );
}

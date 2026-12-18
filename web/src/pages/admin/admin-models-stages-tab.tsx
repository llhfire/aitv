import { Button, Input, Select } from "antd";
import { Link2, ShieldCheck } from "lucide-react";
import { useEffect, useState } from "react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Callout } from "@/components/ui/product/callout";
import type {
    AdminCatalogModel,
    AdminModelChannel,
    AdminStageBindPayload,
    AdminStageBinding,
} from "@/services/api/creative-admin";
import { bindAdminStage, verifyAdminStage } from "@/services/api/creative-admin";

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
    ADMIN_STAGE_FALLBACKS,
    ADMIN_STAGE_KIND_LABELS,
    adminErrorMessage,
    formatCapability,
    formatStageLabel,
} from "./admin-utils";

const MODEL_NAME_PATTERN = /^[A-Za-z0-9][A-Za-z0-9._:/-]{0,159}$/;

/** 合并服务端阶段路由与 15 个系统阶段兜底，确保 voice_transcribe 等全部可控。 */
export function mergeStageRows(apiStages: AdminStageBinding[]): AdminStageBinding[] {
    const byStage = new Map(apiStages.map((stage) => [stage.stage, stage]));
    const rows: AdminStageBinding[] = ADMIN_STAGE_FALLBACKS.map((fallback) => {
        const existing = byStage.get(fallback.stage);
        if (existing) return existing;
        return {
            stage: fallback.stage,
            label: fallback.label,
            kind: fallback.kind,
            model: "",
            endpoint: "",
            verified: false,
            hasKey: false,
            version: 0,
        };
    });
    const known = new Set(rows.map((row) => row.stage));
    for (const extra of apiStages) {
        if (!known.has(extra.stage)) rows.push(extra);
    }
    return rows;
}

function stageKindLabel(kind: string): string {
    return ADMIN_STAGE_KIND_LABELS[kind] ?? kind ?? "—";
}

function normalizeEndpointLoose(value: string): string {
    return value.trim().replace(/\/+$/, "");
}

function channelUnavailableReason(
    model: AdminCatalogModel,
    channels: AdminModelChannel[],
): string {
    const channel = channels.find((item) => item.id === model.channelId);
    if (!channel) return "渠道不存在";
    if (!channel.enabled) return "渠道已停用";
    if (!channel.hasKey) return "渠道缺少密钥";
    return "";
}

export function StagesTable({
    stages,
    verifyingStage = null,
    onBind,
    onVerify,
}: {
    stages: AdminStageBinding[];
    verifyingStage?: string | null;
    onBind?: (stage: AdminStageBinding) => void;
    onVerify?: (stage: AdminStageBinding) => void;
}) {
    const columns: Array<AdminColumn<AdminStageBinding>> = [
        {
            key: "stage",
            header: "业务阶段",
            cell: (stage) => (
                <div className="min-w-[130px]">
                    <p className="text-[var(--fs-caption)] font-medium leading-[18px] text-foreground">
                        {stage.label || formatStageLabel(stage.stage)}
                    </p>
                    <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {stage.stage}
                    </p>
                </div>
            ),
        },
        {
            key: "kind",
            header: "类型",
            cell: (stage) => <AdminStatusBadge tone="neutral">{stageKindLabel(stage.kind)}</AdminStatusBadge>,
        },
        {
            key: "binding",
            header: "绑定模型与端点",
            cell: (stage) =>
                stage.model ? (
                    <div className="min-w-[170px]">
                        <p className="font-mono text-[var(--fs-caption)] font-medium leading-[18px] text-foreground [overflow-wrap:anywhere]">
                            {stage.model}
                        </p>
                        <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                            {stage.endpoint || "—"}
                        </p>
                    </div>
                ) : (
                    <span className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">未绑定</span>
                ),
        },
        {
            key: "verified",
            header: "验证状态",
            cell: (stage) => (
                <div className="flex flex-wrap items-center gap-1.5">
                    <AdminStatusBadge tone={stage.verified ? "success" : "warning"}>
                        {stage.verified ? "已验证" : "未验证"}
                    </AdminStatusBadge>
                    {stage.model && !stage.hasKey ? (
                        <AdminStatusBadge tone="error">缺少密钥</AdminStatusBadge>
                    ) : null}
                    <span className="whitespace-nowrap text-[var(--fs-caption)] leading-[18px] tabular-nums text-muted-foreground">
                        v{stage.version}
                    </span>
                </div>
            ),
        },
        {
            key: "actions",
            header: "操作",
            align: "right",
            cell: (stage) => {
                const verifyDisabled = !stage.model || !stage.hasKey || Boolean(verifyingStage);
                return (
                    <div className="flex flex-wrap justify-end gap-1.5">
                        <Button
                            size="small"
                            icon={<Link2 className="size-3.5" />}
                            disabled={Boolean(verifyingStage)}
                            onClick={() => onBind?.(stage)}
                        >
                            {stage.model ? "修改绑定" : "绑定模型"}
                        </Button>
                        <Button
                            size="small"
                            icon={<ShieldCheck className="size-3.5" />}
                            loading={verifyingStage === stage.stage}
                            disabled={verifyDisabled && verifyingStage !== stage.stage}
                            title={!stage.model ? "请先绑定模型" : !stage.hasKey ? "绑定配置缺少密钥，请重新绑定" : "验证模型连通性"}
                            onClick={() => onVerify?.(stage)}
                        >
                            一键验证
                        </Button>
                    </div>
                );
            },
        },
    ];
    return (
        <AdminTable
            caption="业务阶段路由列表（15 个系统阶段）"
            columns={columns}
            rows={stages}
            rowKey={(stage) => stage.stage}
            emptyTitle="暂无业务阶段"
            emptyDescription="系统阶段目录尚未加载，请刷新重试。"
        />
    );
}

type BindMode = "catalog" | "manual";

function StageBindDialog({
    open,
    initial,
    catalog,
    channels,
    onClose,
    onSaved,
}: {
    open: boolean;
    initial: AdminStageBinding | null;
    catalog: AdminCatalogModel[];
    channels: AdminModelChannel[];
    onClose: () => void;
    onSaved: (stage: AdminStageBinding) => void;
}) {
    const [mode, setMode] = useState<BindMode>("catalog");
    const [catalogModelId, setCatalogModelId] = useState("");
    const [model, setModel] = useState("");
    const [endpoint, setEndpoint] = useState("");
    const [key, setKey] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [fieldError, setFieldError] = useState("");
    const [modelError, setModelError] = useState("");
    const [keyError, setKeyError] = useState("");

    useEffect(() => {
        if (!open || !initial) return;
        const matched = initial.model
            ? catalog.find((item) => {
                  if (item.modelId !== initial.model) return false;
                  const channel = channels.find((entry) => entry.id === item.channelId);
                  return !initial.endpoint || !channel || normalizeEndpointLoose(channel.baseUrl) === normalizeEndpointLoose(initial.endpoint);
              })
            : undefined;
        setMode(matched ? "catalog" : "manual");
        setCatalogModelId(matched?.id ?? "");
        setModel(initial.model ?? "");
        setEndpoint(initial.endpoint ?? "");
        setKey("");
        setBusy(false);
        setError("");
        setFieldError("");
        setModelError("");
        setKeyError("");
    }, [open, initial, catalog, channels]);

    const firstAvailable = catalog.find((item) => !channelUnavailableReason(item, channels));
    const catalogOptions = catalog.map((item) => {
        const reason = channelUnavailableReason(item, channels);
        const channelName = channels.find((channel) => channel.id === item.channelId)?.name ?? item.channelId;
        return {
            value: item.id,
            disabled: Boolean(reason),
            label: `${item.displayName || item.modelId}（${item.modelId}）· ${formatCapability(item.capability)} · ${channelName}${reason ? `（${reason}）` : ""}`,
        };
    });

    useEffect(() => {
        if (!open || mode !== "catalog") return;
        if (!catalogModelId && firstAvailable) setCatalogModelId(firstAvailable.id);
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [open, mode]);

    async function handleSave() {
        if (!initial || busy) return;
        setError("");
        setFieldError("");
        setModelError("");
        setKeyError("");
        let payload: AdminStageBindPayload;
        if (mode === "catalog") {
            if (!catalogModelId) {
                setFieldError(
                    catalog.length === 0
                        ? "平台模型池为空，请先到「平台模型池」导入或新增模型。"
                        : "请选择要绑定的平台模型；若所有模型均不可用，请先启用其所属渠道并配置密钥。",
                );
                return;
            }
            const chosen = catalog.find((item) => item.id === catalogModelId);
            const reason = chosen ? channelUnavailableReason(chosen, channels) : "模型不存在";
            if (reason) {
                setFieldError(`所选模型当前不可绑定：${reason}。请先在渠道池启用渠道并配置密钥。`);
                return;
            }
            payload = { stage: initial.stage, catalogModelId };
        } else {
            const trimmedModel = model.trim();
            const trimmedEndpoint = endpoint.trim();
            const trimmedKey = key.trim();
            if (!MODEL_NAME_PATTERN.test(trimmedModel)) {
                setModelError("模型名需以字母或数字开头，只能包含字母、数字及 . _ : / -，最长 160 字符。");
                return;
            }
            if (!trimmedEndpoint) {
                setFieldError("请填写模型端点 Endpoint。");
                return;
            }
            if (!/^https?:\/\//i.test(trimmedEndpoint) || trimmedEndpoint.length > 512) {
                setFieldError("Endpoint 必须以 http:// 或 https:// 开头，且不超过 512 字符。");
                return;
            }
            if (trimmedKey !== key || key.includes("\n") || key.includes("\r")) {
                setKeyError("密钥首尾不能包含空白或换行字符。");
                return;
            }
            const sameEndpoint =
                Boolean(initial.hasKey) &&
                normalizeEndpointLoose(initial.endpoint) === normalizeEndpointLoose(trimmedEndpoint);
            if (!sameEndpoint && !trimmedKey) {
                setKeyError(
                    initial.hasKey
                        ? "更换 Endpoint 时必须重新填写 API Key（旧密钥不会转发到新主机）。"
                        : "该阶段尚无密钥，必须填写 API Key。",
                );
                return;
            }
            if (trimmedKey.length > 4096) {
                setKeyError("API Key 不能超过 4096 个字符。");
                return;
            }
            payload = {
                stage: initial.stage,
                model: trimmedModel,
                endpoint: trimmedEndpoint,
                key: trimmedKey || undefined,
            };
        }
        setBusy(true);
        try {
            const saved = await bindAdminStage(payload, freshRequestSignal());
            onSaved(saved);
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "绑定业务阶段失败，请核对配置后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={open}
            title={initial ? `绑定模型 · ${initial.label || formatStageLabel(initial.stage)}` : "绑定模型"}
            onClose={onClose}
            onConfirm={() => void handleSave()}
            confirmText="保存绑定并重置验证"
            busy={busy}
            width={580}
        >
            {initial ? (
                <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    阶段 <span className="font-mono text-foreground">{initial.stage}</span> · 类型{" "}
                    {stageKindLabel(initial.kind)}。保存后将写入新版本并重置为「未验证」，需重新一键验证。
                </p>
            ) : null}
            <AdminField label="绑定方式">
                <SegmentedControl<BindMode>
                    value={mode}
                    onChange={setMode}
                    ariaLabel="阶段绑定方式"
                    options={[
                        { value: "catalog", label: "平台模型池绑定" },
                        { value: "manual", label: "手动绑定" },
                    ]}
                />
            </AdminField>

            {mode === "catalog" ? (
                <>
                    <AdminField
                        label="平台模型池"
                        htmlFor="admin-stage-catalog-model"
                        error={fieldError}
                        hint="选择后同步该模型的渠道端点与加密密钥，并继承模型的验证状态。"
                    >
                        <Select
                            id="admin-stage-catalog-model"
                            value={catalogModelId || undefined}
                            onChange={setCatalogModelId}
                            placeholder="选择已上架/已配置的平台模型"
                            aria-label="平台模型池模型"
                            options={catalogOptions}
                            showSearch
                            optionFilterProp="label"
                            className="w-full"
                            notFoundContent={<span className="text-[var(--fs-caption)] text-muted-foreground">平台模型池为空</span>}
                        />
                    </AdminField>
                    {catalog.length === 0 ? (
                        <Callout tone="warning">平台模型池为空，请先到「平台模型池」新增或从渠道拉取模型目录。</Callout>
                    ) : null}
                </>
            ) : (
                <>
                    <Callout tone="info">手动绑定不会把旧密钥转发到新 Endpoint；更换端点时必须重新填写 API Key。</Callout>
                    <AdminField label="模型名" htmlFor="admin-stage-model" error={modelError}>
                        <Input
                            id="admin-stage-model"
                            value={model}
                            onChange={(event) => setModel(event.target.value)}
                            maxLength={160}
                            placeholder="例如：gpt-4o-mini / doubao-seedance-2-5-flash"
                            aria-label="手动绑定模型名"
                            status={modelError ? "error" : undefined}
                        />
                    </AdminField>
                    <AdminField label="Endpoint" htmlFor="admin-stage-endpoint" error={fieldError}>
                        <Input
                            id="admin-stage-endpoint"
                            value={endpoint}
                            onChange={(event) => setEndpoint(event.target.value)}
                            maxLength={512}
                            placeholder="https://api.example.com/v1"
                            aria-label="手动绑定 Endpoint"
                            status={fieldError ? "error" : undefined}
                        />
                    </AdminField>
                    <AdminField
                        label={initial?.hasKey ? "API Key（同 Endpoint 可留空沿用）" : "API Key"}
                        htmlFor="admin-stage-key"
                        error={keyError}
                        hint="密钥仅加密保存在服务端，不会回显到浏览器。"
                    >
                        <Input.Password
                            id="admin-stage-key"
                            value={key}
                            onChange={(event) => setKey(event.target.value)}
                            autoComplete="off"
                            maxLength={4096}
                            placeholder={
                                initial?.hasKey
                                    ? "留空仅在 Endpoint 未变化时沿用现有密钥"
                                    : "该阶段尚无密钥，必须填写"
                            }
                            aria-label="阶段模型 API Key"
                            status={keyError ? "error" : undefined}
                        />
                    </AdminField>
                </>
            )}

            {error ? <Callout tone="error">{error}</Callout> : null}
        </AdminModal>
    );
}

export function StagesTab({
    stages,
    catalog,
    channels,
    reload,
    setNotice,
}: {
    stages: AdminStageBinding[];
    catalog: AdminCatalogModel[];
    channels: AdminModelChannel[];
    reload: () => void;
    setNotice: (notice: AdminNoticePayload | null) => void;
}) {
    const [dialogOpen, setDialogOpen] = useState(false);
    const [bindingStage, setBindingStage] = useState<AdminStageBinding | null>(null);
    const [verifyingStage, setVerifyingStage] = useState<string | null>(null);

    async function handleVerify(stage: AdminStageBinding) {
        if (verifyingStage) return;
        setVerifyingStage(stage.stage);
        try {
            await verifyAdminStage(stage.stage, freshRequestSignal());
            setNotice({
                tone: "success",
                text: `阶段「${stage.label || formatStageLabel(stage.stage)}」验证通过，可用于线上任务。`,
            });
            reload();
        } catch (caught) {
            setNotice({
                tone: "error",
                text: adminErrorMessage(caught, `阶段「${stage.label || formatStageLabel(stage.stage)}」验证失败，请检查端点与密钥。`),
            });
        } finally {
            setVerifyingStage(null);
        }
    }

    const verifiedCount = stages.filter((stage) => stage.verified).length;
    const boundCount = stages.filter((stage) => Boolean(stage.model)).length;

    return (
        <div className="flex flex-col gap-4">
            <Callout tone="info" title="业务阶段路由（共 15 个系统阶段，含语音转写 voice_transcribe）">
                每个阶段必须绑定可用模型并验证通过后才会被任务运行时采用；修改绑定会提升版本号并重置验证状态。
            </Callout>
            <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                共 {stages.length} 个阶段，已绑定 {boundCount} 个，已验证 {verifiedCount} 个。
            </p>
            <StagesTable
                stages={stages}
                verifyingStage={verifyingStage}
                onBind={(stage) => {
                    setBindingStage(stage);
                    setDialogOpen(true);
                }}
                onVerify={(stage) => void handleVerify(stage)}
            />
            <StageBindDialog
                open={dialogOpen}
                initial={bindingStage}
                catalog={catalog}
                channels={channels}
                onClose={() => setDialogOpen(false)}
                onSaved={(stage) => {
                    setNotice({
                        tone: "success",
                        text: `阶段「${stage.label || formatStageLabel(stage.stage)}」绑定已保存，请重新一键验证。`,
                    });
                    reload();
                }}
            />
        </div>
    );
}

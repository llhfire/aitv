import { Button, Input } from "antd";
import { KeyRound, Save } from "lucide-react";
import { useEffect, useState } from "react";

import { Callout } from "@/components/ui/product/callout";
import type { AdminExternalConfig } from "@/services/api/creative-admin";
import { saveAdminExternalProvider } from "@/services/api/creative-admin";

import { AdminField, AdminStatusBadge, freshRequestSignal, type AdminNoticePayload } from "./admin-shared";
import { adminErrorMessage } from "./admin-utils";

const EXTERNAL_FALLBACKS: AdminExternalConfig[] = [
    {
        provider: "tikhub",
        label: "TikHub（抖音视频/挂车解析）",
        defaultEndpoint: "https://api.tikhub.io",
        endpoint: "https://api.tikhub.io",
        hasKey: false,
        source: "",
    },
    {
        provider: "justone",
        label: "JustOneAPI（抖音商品 SKU 详情）",
        defaultEndpoint: "https://api.justoneapi.com",
        endpoint: "https://api.justoneapi.com",
        hasKey: false,
        source: "",
    },
];

/** 保证 TikHub 与 JustOneAPI 两个外部数据提供方始终展示在配置列表中。 */
export function mergeExternalConfigs(configs: AdminExternalConfig[]): AdminExternalConfig[] {
    const byProvider = new Map(configs.map((config) => [config.provider, config]));
    const merged = EXTERNAL_FALLBACKS.map((fallback) => byProvider.get(fallback.provider) ?? fallback);
    for (const config of configs) {
        if (!EXTERNAL_FALLBACKS.some((fallback) => fallback.provider === config.provider)) {
            merged.push(config);
        }
    }
    return merged;
}

export function externalSourceLabel(source: string): string {
    switch (source) {
        case "db":
            return "后台加密保存";
        case "env":
            return "环境变量兜底";
        case "":
            return "未配置";
        default:
            return source;
    }
}

function ExternalProviderCard({
    config,
    setNotice,
    reload,
}: {
    config: AdminExternalConfig;
    setNotice: (notice: AdminNoticePayload | null) => void;
    reload: () => void;
}) {
    const [endpoint, setEndpoint] = useState(config.endpoint || config.defaultEndpoint);
    const [key, setKey] = useState("");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");
    const [keyError, setKeyError] = useState("");

    useEffect(() => {
        setEndpoint(config.endpoint || config.defaultEndpoint);
        setKey("");
        setError("");
        setKeyError("");
        // eslint-disable-next-line react-hooks/exhaustive-deps
    }, [config.provider, config.endpoint, config.hasKey, config.source]);

    const dbBacked = config.hasKey && config.source === "db";
    const endpointIsDefault =
        !config.endpoint || config.endpoint === config.defaultEndpoint;

    async function handleSave() {
        if (busy) return;
        setError("");
        setKeyError("");
        const trimmedEndpoint = endpoint.trim();
        if (trimmedEndpoint && (!/^https?:\/\//i.test(trimmedEndpoint) || trimmedEndpoint.length > 512)) {
            setError("Endpoint 必须以 http:// 或 https:// 开头，且不超过 512 字符；留空表示使用默认端点。");
            return;
        }
        if (key !== key.trim() || key.includes("\n") || key.includes("\r")) {
            setKeyError("Token 首尾不能包含空白或换行字符。");
            return;
        }
        if (key.length > 4096) {
            setKeyError("Token 不能超过 4096 个字符。");
            return;
        }
        if (!dbBacked && !key) {
            setKeyError(
                config.source === "env"
                    ? "当前仅由环境变量兜底，保存到后台必须填写 Token。"
                    : "尚未配置 Token，必须填写后才能保存。",
            );
            return;
        }
        setBusy(true);
        try {
            await saveAdminExternalProvider(
                {
                    provider: config.provider,
                    endpoint: trimmedEndpoint || undefined,
                    key,
                },
                freshRequestSignal(),
            );
            setKey("");
            setNotice({
                tone: "success",
                text: `${config.label} 的外部数据接口配置已加密保存。`,
            });
            reload();
        } catch (caught) {
            setError(adminErrorMessage(caught, `${config.label} 配置保存失败，请核对端点与 Token 后重试。`));
        } finally {
            setBusy(false);
        }
    }

    return (
        <section
            aria-label={`${config.label} 外部接口配置`}
            className="rounded-xl border border-border bg-surface p-4"
            data-provider={config.provider}
        >
            <div className="flex flex-wrap items-start justify-between gap-2">
                <div className="min-w-0">
                    <h3 className="text-[var(--fs-heading)] font-semibold leading-6 text-foreground">{config.label}</h3>
                    <p className="mt-0.5 font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                        {config.provider}
                    </p>
                </div>
                <AdminStatusBadge tone={config.hasKey ? "success" : "warning"}>
                    {config.hasKey
                        ? `已配置（${externalSourceLabel(config.source)}）`
                        : "未配置 Token"}
                </AdminStatusBadge>
            </div>

            <dl className="mt-3 grid grid-cols-1 gap-2 rounded-lg border border-border bg-surface-secondary px-3 py-2 text-[var(--fs-caption)] leading-[18px] sm:grid-cols-2">
                <div className="min-w-0">
                    <dt className="text-muted-foreground">当前生效端点</dt>
                    <dd className="font-mono text-foreground [overflow-wrap:anywhere]">
                        {config.endpoint || config.defaultEndpoint}
                        {endpointIsDefault ? (
                            <span className="ml-1.5 font-sans text-muted-foreground">（默认）</span>
                        ) : null}
                    </dd>
                </div>
                <div className="min-w-0">
                    <dt className="text-muted-foreground">默认端点</dt>
                    <dd className="font-mono text-foreground [overflow-wrap:anywhere]">{config.defaultEndpoint}</dd>
                </div>
            </dl>

            <div className="mt-3 flex flex-col gap-3">
                <AdminField label="Endpoint（留空使用默认端点）" htmlFor={`admin-external-endpoint-${config.provider}`}>
                    <Input
                        id={`admin-external-endpoint-${config.provider}`}
                        value={endpoint}
                        onChange={(event) => setEndpoint(event.target.value)}
                        maxLength={512}
                        placeholder={config.defaultEndpoint}
                        aria-label={`${config.label} Endpoint`}
                    />
                </AdminField>
                <AdminField
                    label={dbBacked ? "Token（留空保持现有 Token 不变）" : "Token"}
                    htmlFor={`admin-external-key-${config.provider}`}
                    error={keyError}
                    hint={
                        config.source === "env"
                            ? "当前由环境变量兜底；在后台保存新 Token 后将优先使用后台加密配置。"
                            : "Token 仅加密保存在服务端，保存后不会回显到浏览器或日志。"
                    }
                >
                    <div className="flex flex-wrap items-start gap-2">
                        <Input.Password
                            id={`admin-external-key-${config.provider}`}
                            value={key}
                            onChange={(event) => setKey(event.target.value)}
                            autoComplete="off"
                            maxLength={4096}
                            placeholder={dbBacked ? "留空保持不变，填写则覆盖现有 Token" : "请输入服务商 Token"}
                            aria-label={`${config.label} Token`}
                            status={keyError ? "error" : undefined}
                            className="min-w-[220px] flex-1"
                            prefix={<KeyRound className="size-4 text-muted-foreground" aria-hidden />}
                        />
                        <Button
                            type="primary"
                            icon={<Save className="size-4" />}
                            loading={busy}
                            onClick={() => void handleSave()}
                        >
                            保存配置
                        </Button>
                    </div>
                </AdminField>
                {error ? <Callout tone="error">{error}</Callout> : null}
            </div>
        </section>
    );
}

export function ExternalConfigCards({
    configs,
    setNotice,
    reload,
}: {
    configs: AdminExternalConfig[];
    setNotice: (notice: AdminNoticePayload | null) => void;
    reload: () => void;
}) {
    const merged = mergeExternalConfigs(configs);
    return (
        <div className="grid grid-cols-1 gap-4 2xl:grid-cols-2">
            {merged.map((config) => (
                <ExternalProviderCard key={config.provider} config={config} setNotice={setNotice} reload={reload} />
            ))}
        </div>
    );
}

export function ExternalTab({
    configs,
    reload,
    setNotice,
}: {
    configs: AdminExternalConfig[];
    reload: () => void;
    setNotice: (notice: AdminNoticePayload | null) => void;
}) {
    return (
        <div className="flex flex-col gap-4">
            <Callout tone="info" title="外部数据接口（服务端加密 Token）">
                达人带货的商品解析与工具箱的视频处理在此配置。凭证在服务端加密保存。更改视频处理地址时需重新填写凭证，并在场景定价中按次启用工具。
            </Callout>
            <ExternalConfigCards configs={configs} setNotice={setNotice} reload={reload} />
        </div>
    );
}

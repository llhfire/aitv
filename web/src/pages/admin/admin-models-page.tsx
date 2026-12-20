import { Button } from "antd";
import { RefreshCw } from "lucide-react";
import { useState } from "react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Callout } from "@/components/ui/product/callout";
import { getAdminModelCenter } from "@/services/api/creative-admin";

import {
    AdminForbidden,
    AdminLoadingBlock,
    AdminNotice,
    AdminPage,
    AdminSection,
    useAdminQuery,
    type AdminNoticePayload,
} from "./admin-shared";
import { CatalogTab } from "./admin-models-catalog-tab";
import { ChannelsTab } from "./admin-models-channels-tab";
import { ExternalTab } from "./admin-models-external-tab";
import { StagesTab, mergeStageRows } from "./admin-models-stages-tab";

type ModelTab = "channels" | "catalog" | "stages" | "external";

export const MODEL_CENTER_DECLARATION =
    "平台模型渠道、密钥与上下架均在此统一管理；前台用户端仅可从已上架模型中选择，无法查看或配置渠道与密钥。";

export const MODEL_CENTER_TABS: Array<{ value: ModelTab; label: string }> = [
    { value: "channels", label: "上游渠道池" },
    { value: "catalog", label: "平台模型池" },
    { value: "stages", label: "业务阶段路由" },
    { value: "external", label: "外部数据接口" },
];

export default function AdminModelsPage() {
    const [tab, setTab] = useState<ModelTab>("channels");
    const [notice, setNotice] = useState<AdminNoticePayload | null>(null);
    const result = useAdminQuery(
        (signal) => getAdminModelCenter(signal),
        [],
        "模型配置中心加载失败，请稍后重试。",
    );

    if (result.forbidden) {
        return (
            <AdminPage title="模型配置" description="统一管理上游渠道、平台模型池、业务阶段路由与外部数据接口。">
                <AdminForbidden description="当前账号不具备平台运营管理员权限，无法查看或配置模型渠道与密钥。" />
            </AdminPage>
        );
    }

    const data = result.data;

    return (
        <AdminPage
            title="模型配置"
            description="统一管理上游渠道、平台模型池、业务阶段路由与外部数据接口。"
            actions={
                <Button
                    icon={<RefreshCw className={result.loading ? "size-4 animate-spin" : "size-4"} />}
                    loading={result.loading && !result.initialLoading}
                    onClick={result.reload}
                >
                    刷新配置
                </Button>
            }
        >
            <Callout tone="info" title="统一管理声明">
                {MODEL_CENTER_DECLARATION}
            </Callout>

            <AdminNotice notice={notice} onClose={() => setNotice(null)} />

            {result.error && data ? <Callout tone="error">{result.error}</Callout> : null}

            <SegmentedControl<ModelTab>
                value={tab}
                onChange={setTab}
                ariaLabel="模型配置中心子页签"
                options={MODEL_CENTER_TABS}
            />

            {result.initialLoading ? (
                <AdminLoadingBlock label="正在加载模型配置中心…" />
            ) : !data ? (
                result.error ? (
                    <Callout tone="error" title="模型配置中心加载失败">
                        {result.error}
                    </Callout>
                ) : (
                    <AdminLoadingBlock label="暂无模型配置数据" />
                )
            ) : (
                <AdminSection
                    title={MODEL_CENTER_TABS.find((item) => item.value === tab)?.label ?? "模型配置"}
                    description={
                        tab === "channels"
                            ? "管理上游模型渠道、加密密钥、并发与超时配置，可探测渠道模型目录。"
                            : tab === "catalog"
                              ? "管理平台模型池、能力类型、成本与价格倍率，并控制前台上下架。"
                              : tab === "stages"
                                ? "为 15 个系统业务阶段绑定模型并执行一键连通性验证。"
                                : "商城商品查询使用 JustOneAPI。解析视频或笔记中的挂车商品还需配置 TikHub。"
                    }
                >
                    {tab === "channels" ? (
                        <ChannelsTab channels={data.channels} reload={result.reload} setNotice={setNotice} />
                    ) : tab === "catalog" ? (
                        <CatalogTab
                            catalog={data.catalog}
                            channels={data.channels}
                            reload={result.reload}
                            setNotice={setNotice}
                        />
                    ) : tab === "stages" ? (
                        <StagesTab
                            stages={mergeStageRows(data.stages)}
                            catalog={data.catalog}
                            channels={data.channels}
                            reload={result.reload}
                            setNotice={setNotice}
                        />
                    ) : (
                        <ExternalTab configs={data.external} reload={result.reload} setNotice={setNotice} />
                    )}
                </AdminSection>
            )}
        </AdminPage>
    );
}

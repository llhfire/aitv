import { Button, Input, Select } from "antd";
import { RefreshCw, Search } from "lucide-react";
import { useEffect, useState } from "react";

import { Callout } from "@/components/ui/product/callout";
import type { AdminAuditItem } from "@/services/api/creative-admin";
import { listAdminAudits } from "@/services/api/creative-admin";

import {
    AdminForbidden,
    AdminPage,
    AdminPagination,
    AdminSection,
    AdminStatusBadge,
    AdminTable,
    useAdminQuery,
    type AdminColumn,
} from "./admin-shared";
import { formatDateTime } from "./admin-utils";

export const AUDIT_ACTION_LABELS: Record<string, string> = {
    admin_create_account: "后台创建用户",
    account_disable: "禁用用户",
    account_enable: "启用用户",
    account_password_reset: "重置用户密码",
    account_sessions_revoke: "强制下线会话",
    adjust_credits: "用户积分调账",
    org_update: "更新企业配置",
    org_credit_adjust: "企业积分调账",
    org_member_add: "新增企业成员",
    org_member_update: "调整企业成员",
    invite_code_create: "生成邀请码",
    invite_code_update: "更新邀请码",
    scenario_price_save: "保存场景定价",
    model_stage_price: "保存阶段定价",
    model_channel_save: "保存上游渠道",
    model_channel_delete: "删除上游渠道",
    catalog_model_save: "保存平台模型",
    catalog_model_delete: "删除平台模型",
    model_stage_save: "保存阶段模型配置",
    model_stage_bind: "绑定阶段模型",
    model_stage_verify: "验证阶段模型",
    external_config_save: "保存外部数据接口",
    system_settings_update: "更新系统设置",
};

export function formatAuditAction(action: string): string {
    if (!action) return "—";
    return AUDIT_ACTION_LABELS[action] ?? action;
}

export function AuditsTable({
    audits,
    loading = false,
    error = "",
}: {
    audits: AdminAuditItem[];
    loading?: boolean;
    error?: string;
}) {
    const columns: Array<AdminColumn<AdminAuditItem>> = [
        {
            key: "createdAt",
            header: "时间",
            cell: (audit) => (
                <div className="whitespace-nowrap">
                    <p className="text-[var(--fs-caption)] leading-[18px] tabular-nums text-foreground">
                        {formatDateTime(audit.createdAt)}
                    </p>
                    <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {audit.id}
                    </p>
                </div>
            ),
        },
        {
            key: "actor",
            header: "操作人",
            cell: (audit) => (
                <div className="min-w-[100px]">
                    <p className="text-[var(--fs-caption)] font-medium leading-[18px] text-foreground [overflow-wrap:anywhere]">
                        {audit.actorUsername || "—"}
                    </p>
                    <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {audit.actorId || "—"}
                    </p>
                </div>
            ),
        },
        {
            key: "action",
            header: "操作动作",
            cell: (audit) => (
                <div className="min-w-[120px]">
                    <AdminStatusBadge tone="info">{formatAuditAction(audit.action)}</AdminStatusBadge>
                    <p className="mt-1 font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {audit.action || "—"}
                    </p>
                </div>
            ),
        },
        {
            key: "target",
            header: "目标对象",
            cell: (audit) => (
                <div className="min-w-[110px]">
                    <p className="text-[var(--fs-caption)] leading-[18px] text-foreground [overflow-wrap:anywhere]">
                        {audit.targetType || "—"}
                    </p>
                    <p className="font-mono text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                        {audit.targetId || "—"}
                    </p>
                </div>
            ),
        },
        {
            key: "detail",
            header: "详情 / 原因",
            cell: (audit) => (
                <div className="min-w-[180px] max-w-[360px] whitespace-normal text-[var(--fs-caption)] leading-[18px] [overflow-wrap:anywhere]">
                    {audit.detail ? <p className="text-foreground">{audit.detail}</p> : null}
                    {audit.reason ? <p className="text-muted-foreground">原因：{audit.reason}</p> : null}
                    {!audit.detail && !audit.reason ? <p className="text-muted-foreground">—</p> : null}
                </div>
            ),
        },
    ];
    return (
        <AdminTable
            caption="审计日志列表"
            columns={columns}
            rows={audits}
            rowKey={(audit) => audit.id}
            loading={loading}
            error={error}
            emptyTitle="暂无审计记录"
            emptyDescription="当前筛选条件下没有任何后台操作留痕。"
        />
    );
}

export default function AdminAuditsPage() {
    const [action, setAction] = useState("");
    const [queryDraft, setQueryDraft] = useState("");
    const [query, setQuery] = useState("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);

    useEffect(() => {
        const timer = window.setTimeout(() => {
            setQuery(queryDraft.trim());
            setPage(1);
        }, 300);
        return () => window.clearTimeout(timer);
    }, [queryDraft]);

    const result = useAdminQuery(
        (signal) =>
            listAdminAudits(
                {
                    action: action || undefined,
                    query: query || undefined,
                    page,
                    pageSize,
                },
                signal,
            ),
        [action, query, page, pageSize],
        "审计日志加载失败，请稍后重试。",
    );

    if (result.forbidden) {
        return (
            <AdminPage title="审计日志" description="检索后台敏感操作留痕，按操作类型与关键字过滤。">
                <AdminForbidden description="当前账号不具备平台运营管理员权限，无法查看审计日志。" />
            </AdminPage>
        );
    }

    const audits = result.data?.audits ?? [];
    const total = result.data?.total ?? 0;

    return (
        <AdminPage
            title="审计日志"
            description="检索后台敏感操作留痕，按操作类型与关键字过滤，记录按时间倒序展示。"
            actions={
                <Button
                    icon={<RefreshCw className={result.loading ? "size-4 animate-spin" : "size-4"} />}
                    loading={result.loading && !result.initialLoading}
                    onClick={result.reload}
                >
                    刷新日志
                </Button>
            }
        >
            {result.error && audits.length > 0 ? <Callout tone="error">{result.error}</Callout> : null}

            <AdminSection title="操作日志检索" description={`共 ${total} 条审计记录`}>
                <div className="flex flex-wrap items-center gap-2">
                    <Select
                        value={action || "all"}
                        aria-label="按操作类型筛选"
                        className="w-[220px]"
                        showSearch
                        optionFilterProp="label"
                        options={[
                            { value: "all", label: "全部操作类型" },
                            ...Object.entries(AUDIT_ACTION_LABELS).map(([value, label]) => ({
                                value,
                                label: `${label}（${value}）`,
                            })),
                        ]}
                        onChange={(value) => {
                            setAction(value === "all" ? "" : value);
                            setPage(1);
                        }}
                    />
                    <Input
                        value={queryDraft}
                        onChange={(event) => setQueryDraft(event.target.value)}
                        allowClear
                        prefix={<Search className="size-4 text-muted-foreground" aria-hidden />}
                        placeholder="搜索操作人 / 目标 ID / 详情 / 原因"
                        aria-label="搜索审计日志关键字"
                        className="w-full sm:w-[300px]"
                    />
                </div>

                <div className="mt-3">
                    <AuditsTable
                        audits={audits}
                        loading={result.initialLoading}
                        error={audits.length === 0 ? result.error : ""}
                    />
                </div>

                <AdminPagination
                    page={page}
                    pageSize={pageSize}
                    total={total}
                    label="审计日志分页"
                    onChange={(nextPage, nextPageSize) => {
                        setPage(nextPageSize === pageSize ? nextPage : 1);
                        setPageSize(nextPageSize);
                    }}
                />
            </AdminSection>
        </AdminPage>
    );
}

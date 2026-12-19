import { Button, Input, Select } from "antd";
import { Check, Copy, RotateCw, Search } from "lucide-react";
import { useEffect, useState } from "react";

import type { AdminEnterpriseApplication } from "@/services/api/creative-admin";
import { listAdminEnterpriseApplications, reviewAdminEnterpriseApplication } from "@/services/api/creative-admin";

import {
    AdminField,
    AdminForbidden,
    AdminModal,
    AdminPagination,
    AdminSection,
    AdminStatusBadge,
    AdminTable,
    copyTextToClipboard,
    freshRequestSignal,
    useAdminQuery,
    type AdminColumn,
    type AdminNoticePayload,
} from "./admin-shared";
import { adminErrorMessage, formatDateTime } from "./admin-utils";

const STATUS_LABELS: Record<AdminEnterpriseApplication["status"], string> = {
    pending: "待审核",
    approved: "已通过",
    rejected: "已驳回",
};

const STATUS_TONES: Record<AdminEnterpriseApplication["status"], "warning" | "success" | "error"> = {
    pending: "warning",
    approved: "success",
    rejected: "error",
};

type ReviewAction = "approve" | "reject";

type ReviewResult = {
    application: AdminEnterpriseApplication;
    inviteCode?: { code: string; maxUses: number; note: string };
    organization?: { id: string; name: string };
};

export function EnterpriseApplicationsTab({ onNotice }: { onNotice: (notice: AdminNoticePayload) => void }) {
    const [queryDraft, setQueryDraft] = useState("");
    const [query, setQuery] = useState("");
    const [status, setStatus] = useState<"" | AdminEnterpriseApplication["status"]>("");
    const [page, setPage] = useState(1);
    const [pageSize, setPageSize] = useState(20);
    const [reviewTarget, setReviewTarget] = useState<AdminEnterpriseApplication | null>(null);
    const [reviewAction, setReviewAction] = useState<ReviewAction>("approve");
    const [reviewNote, setReviewNote] = useState("");
    const [reviewBusy, setReviewBusy] = useState(false);
    const [reviewError, setReviewError] = useState("");
    const [reviewResult, setReviewResult] = useState<ReviewResult | null>(null);
    const [copied, setCopied] = useState(false);

    useEffect(() => {
        const timer = window.setTimeout(() => {
            setQuery(queryDraft.trim());
            setPage(1);
        }, 300);
        return () => window.clearTimeout(timer);
    }, [queryDraft]);

    const result = useAdminQuery(
        (signal) =>
            listAdminEnterpriseApplications(
                {
                    status: status || undefined,
                    query: query || undefined,
                    page,
                    pageSize,
                },
                signal,
            ),
        [status, query, page, pageSize],
        "企业入驻申请加载失败，请稍后重试。",
    );

    if (result.forbidden) {
        return <AdminForbidden description="当前账号不具备平台运营管理员权限，无法查看企业入驻申请。" />;
    }

    const applications = result.data?.applications ?? [];
    const total = result.data?.total ?? 0;

    function openReview(app: AdminEnterpriseApplication, action: ReviewAction) {
        setReviewTarget(app);
        setReviewAction(action);
        setReviewNote("");
        setReviewError("");
        setReviewResult(null);
        setCopied(false);
    }

    async function handleReview() {
        if (!reviewTarget || reviewBusy) return;
        setReviewBusy(true);
        setReviewError("");
        try {
            const data = await reviewAdminEnterpriseApplication(
                reviewTarget.id,
                { decision: reviewAction, ...(reviewNote.trim() ? { note: reviewNote.trim() } : {}) },
                freshRequestSignal(),
            );
            setReviewResult(data);
            onNotice({
                tone: "success",
                text:
                    reviewAction === "approve"
                        ? `已通过「${data.application.companyName}」的入驻申请并生成企业邀请码。`
                        : `已驳回「${data.application.companyName}」的入驻申请。`,
            });
            result.reload();
            if (reviewAction === "reject") setReviewTarget(null);
        } catch (caught) {
            setReviewError(adminErrorMessage(caught, "审核提交失败，请稍后重试。"));
        } finally {
            setReviewBusy(false);
        }
    }

    const columns: Array<AdminColumn<AdminEnterpriseApplication>> = [
        {
            key: "company",
            header: "公司 / 申请人",
            cell: (app) => (
                <div className="min-w-[160px]">
                    <p className="font-medium leading-[22px] text-foreground [overflow-wrap:anywhere]">{app.companyName}</p>
                    <p className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                        {app.contactName} · {app.contactPhone}
                    </p>
                </div>
            ),
        },
        {
            key: "contact",
            header: "联系邮箱 / 说明",
            cell: (app) => (
                <div className="max-w-[260px] text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                    <p className="[overflow-wrap:anywhere]">{app.contactEmail || "未填写邮箱"}</p>
                    {app.note ? <p className="mt-1 [overflow-wrap:anywhere]">说明：{app.note}</p> : null}
                </div>
            ),
        },
        {
            key: "status",
            header: "状态",
            cell: (app) => (
                <div className="flex flex-col items-start gap-1">
                    <AdminStatusBadge tone={STATUS_TONES[app.status]}>{STATUS_LABELS[app.status]}</AdminStatusBadge>
                    {app.reviewedAt ? (
                        <span className="whitespace-nowrap text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                            {formatDateTime(app.reviewedAt)}
                        </span>
                    ) : null}
                </div>
            ),
        },
        {
            key: "reviewNote",
            header: "审核备注",
            cell: (app) => (
                <span className="block max-w-[200px] text-[var(--fs-caption)] leading-[18px] text-muted-foreground [overflow-wrap:anywhere]">
                    {app.reviewNote || "—"}
                </span>
            ),
        },
        {
            key: "createdAt",
            header: "提交时间",
            cell: (app) => <span className="whitespace-nowrap tabular-nums text-muted-foreground">{formatDateTime(app.createdAt)}</span>,
        },
        {
            key: "actions",
            header: "操作",
            align: "right",
            cell: (app) =>
                app.status === "pending" ? (
                    <div className="flex flex-wrap justify-end gap-1.5">
                        <Button size="small" type="primary" onClick={() => openReview(app, "approve")}>
                            通过
                        </Button>
                        <Button size="small" danger onClick={() => openReview(app, "reject")}>
                            驳回
                        </Button>
                    </div>
                ) : (
                    <span className="text-[var(--fs-caption)] text-muted-foreground">已处理</span>
                ),
        },
    ];

    return (
        <>
            <AdminSection title="企业入驻申请" description={`共 ${total} 条申请。通过后将自动创建企业组织并生成指定企业成员邀请码。`}>
                <div className="flex flex-wrap items-center gap-2">
                    <Input
                        value={queryDraft}
                        onChange={(event) => setQueryDraft(event.target.value)}
                        allowClear
                        prefix={<Search className="size-4 text-muted-foreground" aria-hidden />}
                        placeholder="搜索公司 / 联系人 / 电话 / 邮箱"
                        aria-label="搜索企业入驻申请"
                        className="w-full sm:w-[280px]"
                    />
                    <Select
                        value={status || "all"}
                        aria-label="申请状态筛选"
                        className="w-[140px]"
                        options={[
                            { value: "all", label: "全部状态" },
                            { value: "pending", label: "待审核" },
                            { value: "approved", label: "已通过" },
                            { value: "rejected", label: "已驳回" },
                        ]}
                        onChange={(value) => {
                            setStatus(value === "all" ? "" : (value as AdminEnterpriseApplication["status"]));
                            setPage(1);
                        }}
                    />
                    <Button
                        icon={<RotateCw className={result.loading ? "size-4 animate-spin" : "size-4"} />}
                        disabled={result.loading}
                        onClick={result.reload}
                    >
                        刷新
                    </Button>
                </div>
                <div className="mt-3">
                    <AdminTable
                        caption="企业入驻申请列表"
                        columns={columns}
                        rows={applications}
                        rowKey={(app) => app.id}
                        loading={result.initialLoading}
                        error={applications.length === 0 ? result.error : ""}
                        emptyTitle="暂无企业入驻申请"
                        emptyDescription="前台登录页提交企业入驻申请后会显示在这里。"
                    />
                </div>
                <AdminPagination
                    page={page}
                    pageSize={pageSize}
                    total={total}
                    label="企业入驻申请分页"
                    onChange={(nextPage, nextPageSize) => {
                        setPage(nextPageSize === pageSize ? nextPage : 1);
                        setPageSize(nextPageSize);
                    }}
                />
            </AdminSection>

            <AdminModal
                open={Boolean(reviewTarget)}
                title={reviewAction === "approve" ? "通过企业入驻申请" : "驳回企业入驻申请"}
                onClose={() => {
                    if (!reviewBusy) setReviewTarget(null);
                }}
                onConfirm={() => void handleReview()}
                confirmText={reviewResult ? "完成" : reviewAction === "approve" ? "确认通过" : "确认驳回"}
                danger={reviewAction === "reject"}
                busy={reviewBusy}
                width={520}
                footer={
                    reviewResult ? (
                        <div className="flex justify-end">
                            <Button onClick={() => setReviewTarget(null)}>完成</Button>
                        </div>
                    ) : undefined
                }
            >
                {reviewTarget ? (
                    <div className="flex flex-col gap-3">
                        <div className="rounded-lg border border-border bg-surface-secondary p-3 text-[var(--fs-caption)] leading-[18px] text-foreground">
                            <p className="font-medium">{reviewTarget.companyName}</p>
                            <p className="mt-1 text-muted-foreground">
                                联系人：{reviewTarget.contactName} · {reviewTarget.contactPhone}
                                {reviewTarget.contactEmail ? ` · ${reviewTarget.contactEmail}` : ""}
                            </p>
                        </div>
                        {!reviewResult ? (
                            <AdminField label="审核备注（可选）" htmlFor="admin-enterprise-review-note">
                                <Input.TextArea
                                    id="admin-enterprise-review-note"
                                    value={reviewNote}
                                    onChange={(event) => setReviewNote(event.target.value)}
                                    maxLength={500}
                                    rows={3}
                                    aria-label="审核备注"
                                />
                            </AdminField>
                        ) : null}
                        {reviewResult?.inviteCode ? (
                            <div className="rounded-lg border border-border bg-surface p-3">
                                <p className="text-[var(--fs-caption)] font-medium text-foreground">企业组织已开通，请将邀请码发送给申请人完成注册：</p>
                                <div className="mt-2 flex flex-wrap items-center gap-2">
                                    <code className="rounded-md border border-border bg-surface-secondary px-2 py-1 font-mono text-[13px] text-foreground" data-testid="enterprise-invite-code">
                                        {reviewResult.inviteCode.code}
                                    </code>
                                    <Button
                                        size="small"
                                        icon={copied ? <Check className="size-3.5" /> : <Copy className="size-3.5" />}
                                        onClick={() => {
                                            void copyTextToClipboard(reviewResult.inviteCode!.code).then((ok) => {
                                                if (ok) setCopied(true);
                                            });
                                        }}
                                    >
                                        {copied ? "已复制" : "复制邀请码"}
                                    </Button>
                                </div>
                                <p className="mt-2 text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                                    邀请类型：指定企业成员 · 可用 {reviewResult.inviteCode.maxUses} 次。申请人注册时选择「企业团队」并填写该邀请码即可加入「{reviewResult.organization?.name || reviewResult.application.companyName}」。
                                </p>
                            </div>
                        ) : null}
                        {reviewError ? (
                            <p role="alert" className="text-[var(--fs-caption)] leading-[18px] text-status-error">
                                {reviewError}
                            </p>
                        ) : null}
                    </div>
                ) : null}
            </AdminModal>
        </>
    );
}

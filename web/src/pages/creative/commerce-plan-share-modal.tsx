import { Check, Copy, ExternalLink, Link2, Loader2, RefreshCw, Unlink } from "lucide-react";
import { useEffect, useMemo, useState } from "react";

import { AppModal } from "@/components/ui/product/app-modal";
import { Callout } from "@/components/ui/product/callout";
import type { CommerceProject } from "@/services/api/creative-commerce";
import {
    buildCommerceShareUrl,
    createShareLinkForProject,
    revokeShareLinkForProject,
} from "./commerce-workbench-actions";
import {
    COMMERCE_INPUT_CLASS,
    COMMERCE_PRIMARY_BUTTON_CLASS,
    COMMERCE_SECONDARY_BUTTON_CLASS,
    commerceErrorMessage,
} from "./commerce-workbench-shared";

type Feedback = { tone: "info" | "success" | "warning" | "error"; text: string };

export type CommercePlanShareModalProps = {
    open: boolean;
    project: CommerceProject;
    onProjectChange: (project: CommerceProject) => void;
    onClose: () => void;
};

async function writeClipboard(text: string) {
    if (typeof navigator === "undefined" || typeof navigator.clipboard?.writeText !== "function") {
        throw new Error("clipboard_unavailable");
    }
    await navigator.clipboard.writeText(text);
}

export function CommercePlanShareModal({ open, project, onProjectChange, onClose }: CommercePlanShareModalProps) {
    const [busy, setBusy] = useState<"" | "create" | "revoke">("");
    const [feedback, setFeedback] = useState<Feedback | null>(null);
    const [copied, setCopied] = useState(false);

    const shareToken = (project.shareToken ?? "").trim();
    const shareUrl = useMemo(() => {
        if (!shareToken) return "";
        try {
            return buildCommerceShareUrl(shareToken);
        } catch {
            return "";
        }
    }, [shareToken]);

    useEffect(() => {
        if (!open) return;
        setFeedback(null);
        setCopied(false);
    }, [open]);

    async function handleCreate() {
        if (busy) return;
        setBusy("create");
        setFeedback(null);
        try {
            const updated = await createShareLinkForProject(project.id);
            onProjectChange(updated);
            setFeedback({ tone: "success", text: "分享链接已生成，达人打开后可直接查看全部方案与两套脚本。" });
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "生成分享链接失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    async function handleRevoke() {
        if (busy) return;
        setBusy("revoke");
        setFeedback(null);
        try {
            const updated = await revokeShareLinkForProject(project.id);
            onProjectChange(updated);
            setCopied(false);
            setFeedback({ tone: "success", text: "分享链接已失效，原链接将无法继续访问。" });
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "撤销分享链接失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    async function handleCopy() {
        if (!shareUrl) return;
        try {
            await writeClipboard(shareUrl);
            setCopied(true);
            setFeedback({ tone: "success", text: "分享链接已复制到剪贴板。" });
        } catch {
            setFeedback({ tone: "error", text: "复制失败，请手动选中链接复制。" });
        }
    }

    return (
        <AppModal
            open={open}
            title="分享方案给达人"
            footer={null}
            width={620}
            onCancel={onClose}
            styles={{ body: { paddingTop: 8 } }}
            className="commerce-plan-share-modal"
        >
            <div className="space-y-3">
                {feedback ? (
                    <Callout tone={feedback.tone} onClose={() => setFeedback(null)}>
                        <span role="status" aria-live="polite">
                            {feedback.text}
                        </span>
                    </Callout>
                ) : null}

                <div className="rounded-lg border border-border bg-surface-secondary p-3 text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                    分享页为只读视图，达人可查看商品信息、全部脚本方案、口播文案、分镜安排、视频槽位时间轴与 AI 元素植入位置，选择其中一套方案继续拍摄或进入后续制作。
                </div>

                {shareToken && shareUrl ? (
                    <div className="space-y-2">
                        <label htmlFor="commerce-share-url" className="block text-[var(--fs-caption)] font-medium text-foreground">
                            只读分享链接
                        </label>
                        <div className="flex flex-wrap items-center gap-2">
                            <input
                                id="commerce-share-url"
                                type="text"
                                readOnly
                                value={shareUrl}
                                onFocus={(event) => event.currentTarget.select()}
                                className={`${COMMERCE_INPUT_CLASS} min-w-0 flex-1 font-mono text-[var(--fs-caption)]`}
                            />
                            <button type="button" onClick={() => void handleCopy()} className={COMMERCE_SECONDARY_BUTTON_CLASS}>
                                {copied ? <Check className="size-3.5" aria-hidden /> : <Copy className="size-3.5" aria-hidden />}
                                {copied ? "已复制" : "复制链接"}
                            </button>
                        </div>
                        <div className="flex flex-wrap items-center gap-2">
                            <a
                                href={shareUrl}
                                target="_blank"
                                rel="noopener noreferrer"
                                className={COMMERCE_SECONDARY_BUTTON_CLASS}
                            >
                                <ExternalLink className="size-3.5" aria-hidden />
                                打开分享页
                            </a>
                            <button
                                type="button"
                                onClick={() => void handleRevoke()}
                                disabled={Boolean(busy)}
                                className={COMMERCE_SECONDARY_BUTTON_CLASS}
                            >
                                {busy === "revoke" ? (
                                    <Loader2 className="size-3.5 animate-spin" aria-hidden />
                                ) : (
                                    <Unlink className="size-3.5" aria-hidden />
                                )}
                                撤销分享链接
                            </button>
                        </div>
                    </div>
                ) : (
                    <div className="space-y-2">
                        <p className="text-[var(--fs-caption)] text-muted-foreground">
                            尚未生成分享链接。生成后链接仅包含当前项目的最新方案内容，不会暴露内部工作台地址或账号信息。
                        </p>
                        <button
                            type="button"
                            onClick={() => void handleCreate()}
                            disabled={Boolean(busy)}
                            className={COMMERCE_PRIMARY_BUTTON_CLASS}
                        >
                            {busy === "create" ? (
                                <Loader2 className="size-3.5 animate-spin" aria-hidden />
                            ) : (
                                <Link2 className="size-3.5" aria-hidden />
                            )}
                            {busy === "create" ? "生成中…" : "生成分享链接"}
                        </button>
                    </div>
                )}

                {shareToken ? (
                    <div className="flex items-center gap-1.5 text-[var(--fs-caption)] text-muted-foreground">
                        <RefreshCw className="size-3.5" aria-hidden />
                        分享内容会随工作台保存后的方案自动更新；如需停止访问，请撤销链接。
                    </div>
                ) : null}
            </div>
        </AppModal>
    );
}

export default CommercePlanShareModal;

import { AlertTriangle, ArrowRight, X } from "lucide-react";
import { useCallback, useEffect, useState } from "react";
import { Link } from "react-router";

import { listOneClickJobsPage } from "@/services/api/creative-oneclick";
import { isCreativePreviewMode } from "@/services/workspace-mode";
import { useUserStore } from "@/stores/use-user-store";

type AlertCounts = {
    needsAttention: number;
    failed: number;
};

const DISMISS_KEY = "beeftv-task-alert-dismissed";
const POLL_INTERVAL_MS = 30_000;

function signatureOf(counts: AlertCounts) {
    return `${counts.needsAttention}:${counts.failed}`;
}

function readDismissed(): string {
    try {
        return window.sessionStorage.getItem(DISMISS_KEY) ?? "";
    } catch {
        return "";
    }
}

function writeDismissed(signature: string) {
    try {
        window.sessionStorage.setItem(DISMISS_KEY, signature);
    } catch {
        // sessionStorage may be unavailable in restricted browser contexts
    }
}

/**
 * Lightweight task alert surface for the creative workspace. It polls only
 * the lightweight one-click task list counts for the signed-in account and
 * surfaces failed / needs-attention jobs with a direct link to the task
 * center. No cross-account or admin data is read here.
 */
export function TaskAlertToast() {
    const role = useUserStore((state) => state.user?.role);
    const [counts, setCounts] = useState<AlertCounts>({ needsAttention: 0, failed: 0 });
    const [dismissed, setDismissed] = useState(() => readDismissed());
    const enabled = isCreativePreviewMode() && role !== "promoter" && Boolean(role);

    const refresh = useCallback(async (signal?: AbortSignal) => {
        try {
            const [attention, failed] = await Promise.all([
                listOneClickJobsPage({ status: "needs_attention", page: 1, pageSize: 1, signal }),
                listOneClickJobsPage({ status: "failed", page: 1, pageSize: 1, signal }),
            ]);
            if (signal?.aborted) return;
            const next = {
                needsAttention: Number(attention.total) || 0,
                failed: Number(failed.total) || 0,
            };
            setCounts((prev) => (prev.needsAttention === next.needsAttention && prev.failed === next.failed ? prev : next));
        } catch {
            // Keep the previous alert counts; transient polling failures should
            // never interrupt the user's current work.
        }
    }, []);

    useEffect(() => {
        if (!enabled) return;
        const controller = new AbortController();
        void refresh(controller.signal);
        const timer = window.setInterval(() => {
            if (document.visibilityState === "visible") void refresh(controller.signal);
        }, POLL_INTERVAL_MS);
        const onVisible = () => {
            if (document.visibilityState === "visible") void refresh(controller.signal);
        };
        document.addEventListener("visibilitychange", onVisible);
        return () => {
            controller.abort();
            window.clearInterval(timer);
            document.removeEventListener("visibilitychange", onVisible);
        };
    }, [enabled, refresh]);

    if (!enabled) return null;
    const signature = signatureOf(counts);
    if ((counts.needsAttention <= 0 && counts.failed <= 0) || dismissed === signature) return null;

    const parts: string[] = [];
    if (counts.needsAttention > 0) parts.push(`${counts.needsAttention} 个任务待核对`);
    if (counts.failed > 0) parts.push(`${counts.failed} 个任务失败`);

    return (
        <aside className="task-alert-toast" role="status" aria-live="polite" aria-label="任务提醒" data-task-alert>
            <span className="task-alert-toast-icon" aria-hidden>
                <AlertTriangle className="size-4" />
            </span>
            <div className="task-alert-toast-body">
                <p className="task-alert-toast-title">任务提醒</p>
                <p className="task-alert-toast-text">{parts.join("，")}，请前往任务中心查看处理。</p>
                <Link to="/tasks" className="task-alert-toast-link">
                    查看任务
                    <ArrowRight className="size-3.5" aria-hidden />
                </Link>
            </div>
            <button
                type="button"
                className="task-alert-toast-close"
                aria-label="关闭任务提醒"
                onClick={() => {
                    writeDismissed(signature);
                    setDismissed(signature);
                }}
            >
                <X className="size-4" aria-hidden />
            </button>
        </aside>
    );
}

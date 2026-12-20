import { useQuery } from "@tanstack/react-query";
import { Button } from "antd";
import { useState } from "react";

import { CreativeMediaPicker } from "@/components/creative/creative-media-picker";
import { listCreativeLibrary } from "@/services/api/creative-library";
import { errorMessageOf, type OneClickJobDetail, type ReferenceReviewAssets } from "@/services/api/creative-oneclick";

export function canResumeReferenceReview({ job, resume }: OneClickJobDetail) {
    return job.kind === "ad-reference" && job.mode !== "replica" && job.status === "failed" && job.stage?.startsWith("reference-review-") === true
        && resume?.available === true && resume.total === 0 && resume.lines?.length === 1
        && resume.lines[0]?.name === "reference-merge" && resume.lines[0].price === 0;
}

export function ReferenceReviewResume({ jobId, busy, onResume }: {
    jobId: string;
    busy: boolean;
    onResume: (assets: ReferenceReviewAssets) => void;
}) {
    const [open, setOpen] = useState(false);
    const [page, setPage] = useState(1);
    const [mask, setMask] = useState<string[]>([]);
    const [correction, setCorrection] = useState<string[]>([]);
    const [error, setError] = useState("");
    const library = useQuery({
        queryKey: ["reference-review-media", jobId, page],
        queryFn: ({ signal }) => listCreativeLibrary(page, signal),
        enabled: open,
    });
    const picker = {
        mediaKind: "video" as const,
        maxSelect: 1,
        resources: library.data?.resources ?? [],
        page,
        hasNext: library.data?.hasNext ?? false,
        onPageChange: setPage,
        onUploaded: () => {
            if (page === 1) void library.refetch();
            else setPage(1);
        },
        disabled: busy,
    };
    return (
        <details className="rounded-lg border border-border bg-surface p-3" onToggle={(event) => setOpen(event.currentTarget.open)}>
            <summary className="cursor-pointer py-3 text-[var(--fs-body)] font-medium text-foreground">
                更换遮罩与校正视频，重新复核
            </summary>
            <form onSubmit={(event) => {
                event.preventDefault();
                if (busy) return;
                if (!mask[0] || !correction[0]) {
                    setError("请各选择 1 个遮罩视频和校正视频。");
                    return;
                }
                onResume({ editMask: mask[0], editCorrection: correction[0] });
            }}>
                <fieldset className="space-y-3" disabled={busy}>
                    <legend className="text-[var(--fs-caption)] text-muted-foreground">
                        两个视频均需与原片等长、逐帧对齐。复用已生成片段，不重新生成视频，本次 0 积分。
                    </legend>
                    {library.isError && (
                        <div role="alert">
                            {errorMessageOf(library.error, "素材库加载失败")}
                            <Button size="small" htmlType="button" onClick={() => void library.refetch()}>重试</Button>
                        </div>
                    )}
                    <CreativeMediaPicker
                        {...picker}
                        label="黑白遮罩视频（必选）"
                        hint="黑色区域保留原片，白色区域允许替换。"
                        selectedIds={mask}
                        onChange={(next) => { setMask(next); setError(""); }}
                    />
                    <CreativeMediaPicker
                        {...picker}
                        label="校正视频（必选）"
                        hint="复核发现问题时，仅用校正视频替换遮罩内的画面，再复核一次。全部通过后合成。"
                        selectedIds={correction}
                        onChange={(next) => { setCorrection(next); setError(""); }}
                    />
                    {error && <p role="alert">{error}</p>}
                    <Button loading={busy} htmlType="submit">提交校正并重新复核</Button>
                </fieldset>
            </form>
        </details>
    );
}

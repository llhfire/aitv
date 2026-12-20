import { Button } from "antd";
import { Sparkles } from "lucide-react";
import { useEffect, useRef, useState } from "react";

import { errorMessageOf } from "@/services/api/creative-oneclick";
import { optimizeReferencePrompt, type ReferencePrompt, type ReferencePromptRequest } from "@/services/api/creative-tools";

export function useReferencePrompt(
    owner: string,
    input: ReferencePromptRequest,
    onApply: (notes: ReferencePrompt) => void,
) {
    const { referenceVideo, productRefs, productNote, extraNote } = input;
    const [suggestion, setSuggestion] = useState<ReferencePrompt | null>(null);
    const [error, setError] = useState("");
    const [pending, setPending] = useState(false);
    const active = useRef<AbortController | null>(null);

    function cancel() {
        active.current?.abort();
        active.current = null;
        setPending(false);
        setSuggestion(null);
        setError("");
    }

    useEffect(() => {
        cancel();
        return () => active.current?.abort();
    }, [owner, referenceVideo, productRefs, productNote, extraNote]);

    async function optimize() {
        if (!owner || active.current || suggestion) return;
        if (!referenceVideo) return setError("请先选择需要编辑的原视频。");
        if (!productNote.trim() && !extraNote.trim()) return setError("请先写一句想修改或保留的内容。");
        const request = new AbortController();
        active.current = request;
        setPending(true);
        setError("");
        try {
            const notes = await optimizeReferencePrompt(input, request.signal);
            if (!request.signal.aborted) setSuggestion(notes);
        } catch (err) {
            if (!request.signal.aborted) setError(errorMessageOf(err, "提示词优化失败，可继续使用原稿。"));
        } finally {
            if (active.current === request) {
                active.current = null;
                setPending(false);
            }
        }
    }

    function apply() {
        if (suggestion) onApply(suggestion);
        cancel();
    }

    return { pending, suggestion, error, optimize, cancel, apply };
}

export function ReferencePromptReview({
    flow, disabled,
}: {
    flow: ReturnType<typeof useReferencePrompt>;
    disabled: boolean;
}) {
    const { pending, suggestion, error, optimize, cancel, apply } = flow;
    return (
        <div className="space-y-2 text-[var(--fs-body)]">
            <div className="flex flex-wrap items-center gap-2">
                {!suggestion && (
                    <Button htmlType="button" icon={<Sparkles className="size-4" aria-hidden />}
                        disabled={disabled} loading={pending} onClick={() => void optimize()}>
                        优化提示词
                    </Button>
                )}
                {pending && <Button htmlType="button" onClick={cancel}>取消优化</Button>}
                <span role="status" className="text-[var(--fs-caption)] text-muted-foreground">
                    {pending ? "正在分析原片和参考素材，整理编辑指令…" : suggestion
                        ? "优化建议已生成，请选择采用建议或保留原稿。"
                        : "结合原片和参考图生成建议，采用后仍可修改。"}
                </span>
            </div>
            {error && <p role="alert" className="text-destructive">{error}</p>}
            {suggestion && (
                <div className="space-y-3 rounded-lg border border-border bg-surface-secondary p-3">
                    <dl className="space-y-2">
                        <dt className="font-medium">建议的编辑指令</dt>
                        <dd className="whitespace-pre-wrap [overflow-wrap:anywhere]">{suggestion.productNote}</dd>
                        <dt className="font-medium">建议保留的内容</dt>
                        <dd className="whitespace-pre-wrap [overflow-wrap:anywhere]">{suggestion.extraNote}</dd>
                    </dl>
                    <div className="flex flex-wrap gap-2">
                        <Button htmlType="button" onClick={apply} disabled={disabled}>采用建议</Button>
                        <Button htmlType="button" onClick={cancel}>保留原稿</Button>
                    </div>
                </div>
            )}
        </div>
    );
}

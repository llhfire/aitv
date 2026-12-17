import { useCallback, useEffect, useRef } from "react";

import { isAbortError } from "./commerce-workbench-shared";

export type TrackedResult<T> = { aborted: true } | { aborted: false; value: T };

/**
 * 阶段请求守卫：组件卸载（切换阶段 / 切换项目）时中止所有在途请求，
 * 并以 `aborted` 结果告知调用方丢弃迟到的异步回写。
 */
export function useStageRequest() {
    const controllersRef = useRef<Set<AbortController>>(new Set());

    useEffect(
        () => () => {
            for (const controller of controllersRef.current) controller.abort();
            controllersRef.current.clear();
        },
        [],
    );

    const track = useCallback(<T,>(task: (signal: AbortSignal) => Promise<T>): Promise<TrackedResult<T>> => {
        const controller = new AbortController();
        controllersRef.current.add(controller);
        const finish = () => {
            controllersRef.current.delete(controller);
        };
        return task(controller.signal).then(
            (value) => {
                finish();
                return controller.signal.aborted ? ({ aborted: true } as const) : ({ aborted: false, value } as const);
            },
            (error) => {
                finish();
                if (controller.signal.aborted || isAbortError(error)) return { aborted: true } as const;
                throw error;
            },
        );
    }, []);

    return { track };
}

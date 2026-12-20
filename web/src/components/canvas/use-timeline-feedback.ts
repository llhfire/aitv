import { App } from "antd";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { TimelineInlineFeedback } from "./canvas-timeline-inspector";

export function useTimelineFeedback() {
    const { message: appMessage } = App.useApp();
    const [inlineFeedback, setInlineFeedback] = useState<TimelineInlineFeedback | null>(null);
    const feedbackTimerRef = useRef<number | null>(null);
    const showFeedback = useCallback((tone: TimelineInlineFeedback["tone"], text: string) => {
        if (feedbackTimerRef.current !== null) {
            window.clearTimeout(feedbackTimerRef.current);
            feedbackTimerRef.current = null;
        }
        setInlineFeedback({ tone, text });
        if (tone === "info" || tone === "success") {
            feedbackTimerRef.current = window.setTimeout(() => {
                setInlineFeedback(null);
                feedbackTimerRef.current = null;
            }, 3800);
        }
    }, []);
    const dismissFeedback = useCallback(() => {
        if (feedbackTimerRef.current !== null) {
            window.clearTimeout(feedbackTimerRef.current);
            feedbackTimerRef.current = null;
        }
        setInlineFeedback(null);
    }, []);
    useEffect(() => dismissFeedback, [dismissFeedback]);
    const message = useMemo(() => ({
        info: (text: string) => { showFeedback("info", text); appMessage.info(text); },
        success: (text: string) => { showFeedback("success", text); appMessage.success(text); },
        warning: (text: string) => { showFeedback("warning", text); appMessage.warning(text); },
        error: (text: string) => { showFeedback("error", text); appMessage.error(text); },
    }), [appMessage, showFeedback]);
    return { message, inlineFeedback, dismissFeedback };
}

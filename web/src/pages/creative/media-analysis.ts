import type { MediaReport } from "@/services/api/creative-media-tools";
import type { CommerceScriptPlan } from "@/services/api/creative-commerce";

type Row = Record<string, unknown>;
export type Cue = { source: string; start: number; end: number; text: string; channel: "画面" | "口播" | "片段"; box?: number[]; score?: number; speaker?: string; index?: number; variant?: number };
function record(value: unknown): Row {
    return value && typeof value === "object" ? (value as Row) : {};
}
function rows(value: unknown) {
    return Array.isArray(value) ? value.map(record) : [];
}
function number(value: unknown) {
    return typeof value === "number" && Number.isFinite(value) ? value : undefined;
}
function timestamp(x: Row, key: "start" | "end") {
    const ms = number(x[key + "_ms"]) ?? number(x[key + "_time_ms"]);
    if (ms !== undefined) return Math.round(ms);
    const sec = number(x[key + "_time"]) ?? number(x["source_" + key + "_time"]) ?? number(x["clip_" + key + "_time"]) ?? number(x[key]);
    return sec === undefined ? -1 : Math.round(sec * 1000);
}
export function collectCues(report: MediaReport) {
    const cues: Cue[] = [];
    for (const [name, { data }] of Object.entries(report.outputs)) {
        const channel = name === "asr-subtitles" ? "口播" : name === "video-ocr" ? "画面" : "片段";
        const list = [
            ...rows(data.subtitles),
            ...rows(data.segments),
            ...rows(record(data.document).segments),
            ...rows(data.highlight_info),
            ...rows(data.storyline_clips),
            ...rows(data.mixvideo_info ?? data.result_cuts_info).flatMap((v, i) => rows(v.clips).map((row): Row => ({ ...row, variant: i + 1 }))),
            ...(!rows(data.mixvideo_info).length ? rows(data.storyboard_info) : []),
        ];
        for (const row of list) {
            const sources = report.input.resources ?? [];
            const source = sources[number(row.source_video_index) ?? (sources.length === 1 ? 0 : -1)];
            const start = timestamp(row, "start"),
                end = timestamp(row, "end");
            if (!source || start < 0 || end <= start) continue;
            const text = String(row.subtitle_text ?? row.text ?? row.description ?? row.clip_summary ?? row.ocr ?? "");
            const loc = record(row.text_location);
            const coords = [loc.top_left_x, loc.top_left_y, loc.bottom_right_x, loc.bottom_right_y];
            const box = coords.every((v) => number(v) !== undefined) ? (coords as number[]) : undefined;
            cues.push({ source, start, end, text, channel, box, score: number(row.score ?? row.clip_score), speaker: typeof row.speaker === "string" ? row.speaker : undefined, index: number(row.clip_index), variant: number(row.variant) });
        }
    }
    return report.input.action === "review" ? cues.sort((a, b) => a.start - b.start) : cues;
}

const digits = "零一二三四五六七八九";
function normalize(n: string) {
    if (/^\d/.test(n)) return Number(n);
    const pieces = n.replaceAll("两", "二").split("十");
    if (pieces.length === 2) return (pieces[0] ? digits.indexOf(pieces[0]) : 1) * 10 + (pieces[1] ? digits.indexOf(pieces[1]) : 0);
    return digits.indexOf(pieces[0]);
}
function amount(text: string, gift: boolean) {
    const s = text.replace(/\s/g, "");
    const match = gift
        ? s.match(/(?:赠送?|送)(\d+|[零一二两三四五六七八九十]{1,3})/)
        : (s.match(/(?:到手价?|活动价|实付|券后价?|现价|[¥￥])(?:只需|仅需|只要|是|为|[:：¥￥])*(\d+(?:\.\d+)?|[零一二两三四五六七八九十]{1,3})/) ?? (!/原价|划线价|满\d/.test(s) ? s.match(/(\d+(?:\.\d+)?)元/) : null));
    if (!match) return;
    const n = normalize(match[1]);
    return n >= 0 ? n : undefined;
}
export type Issue = { message: string; cue?: Cue; other?: Cue };
export function checkVideo(cues: Cue[], values: Record<string, string>) {
    const issues: Issue[] = [];
    const lines = (k: string) =>
        (values[k] ?? "")
            .split(/[\n，,]/)
            .map((v) => v.trim())
            .filter(Boolean);
    const avoid = lines("avoid");
    for (const channel of ["画面", "口播"] as const) {
        const track = cues.filter((c) => c.channel === channel);
        if (!track.length) {
            issues.push({ message: channel + "未取得带时间的识别记录，请人工检查" });
            continue;
        }
        const full = track
            .map((c) => c.text)
            .join("")
            .replace(/\s/g, "");
        for (const word of lines(channel === "口播" ? "spoken" : "visible")) {
            if (!full.includes(word.replace(/\s/g, ""))) issues.push({ message: channel + "未识别到「" + word + "」，请复查" });
        }
    }
    for (const [field, title] of [
        ["price", "到手价"],
        ["gift", "赠品数量"],
    ]) {
        if (values[field]?.trim() && !cues.some((c) => amount(c.text, field === "gift") !== undefined)) issues.push({ message: "未识别到" + title + "，请人工核对" });
    }
    const recent = new Map<string, number>();
    const voice = cues.filter((c) => c.channel === "口播");
    let pos = 0;
    for (const cue of cues) {
        function flag(message: string, other?: Cue) {
            const key = cue.channel + message;
            if ((recent.get(key) ?? -2000) + 500 < cue.start) issues.push({ message, cue, other });
            recent.set(key, cue.end);
        }
        for (const word of avoid) if (cue.text.includes(word)) flag("命中禁用词「" + word + "」");
        while (pos < voice.length && voice[pos].end <= cue.start) pos++;
        for (const [field, title] of [
            ["price", "价格"],
            ["gift", "赠品数量"],
        ]) {
            const read = (c: Cue) => amount(c.text, field === "gift");
            const n = read(cue);
            if (n === undefined) continue;
            if (values[field]?.trim() && n !== Number(values[field])) flag(title + "疑似不符，识别为 " + n + "，要求为 " + values[field]);
            if (cue.channel === "画面") {
                for (let j = pos; j < voice.length && voice[j].start < cue.end; j++) {
                    const m = read(voice[j]);
                    if (voice[j].end > cue.start && m !== undefined && m !== n) {
                        flag(title + "不一致，画面 " + n + "，口播 " + m, voice[j]);
                        break;
                    }
                }
            }
        }
    }
    return issues;
}
export { buildMediaCutList as cutList } from "./commerce-edl";

export function planFromText(text: string): CommerceScriptPlan {
    const parts = text
        .split(/\n+/)
        .map((x) => x.trim())
        .filter(Boolean);
    return {
        strategySummary: "参考片拍摄稿",
        complianceTips: [],
        shootPrep: { scene: "", outfit: "", lighting: "", cameraParams: "", audioNote: "", props: [] },
        versions: [
            {
                id: "adapted",
                name: "参考片转拍摄方案",
                angle: "参考片结构",
                summary: text,
                durationSec: parts.length * 5,
                shots: parts.map((line, i) => {
                    const parts = line.split(/[｜|]/).map((v) => v.trim());
                    const [section, spokenText, camera, action, overlayHint] = parts.length === 5 ? parts : ["", line, "", "", ""];
                    return { shotNo: String(i + 1), timeRange: "", durationSec: 5, camera, action: [section, action].filter(Boolean).join(" · "), spokenText, overlayHint };
                }),
            },
        ],
    };
}

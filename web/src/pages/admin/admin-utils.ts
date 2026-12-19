import type {
    AdminAccountRole,
    AdminAccountType,
    AdminAnalyticsRange,
    AdminBillingUnit,
    AdminInviteCode,
    AdminOrgRole,
    AdminScenarioCategory,
    AdminTaskItem,
    AdminTaskSource,
    AdminTaskStatus,
    RegistrationMode,
} from "@/services/api/creative-admin";
import { ApiError } from "@/services/api/request";

export const ADMIN_ACCOUNT_TYPE_LABELS: Record<AdminAccountType, string> = {
    personal: "个人账号",
    enterprise: "企业账号",
};

export const ADMIN_ROLE_LABELS: Record<AdminAccountRole, string> = {
    admin: "平台管理员",
    user: "普通用户",
    promoter: "推广员",
};

export function formatAdminRole(role: string): string {
    return ADMIN_ROLE_LABELS[role as AdminAccountRole] ?? role;
}

export const ADMIN_ORG_ROLE_LABELS: Record<AdminOrgRole, string> = {
    org_owner: "企业主账号",
    org_manager: "企业管理员",
    org_member: "企业成员",
};

export const ADMIN_TASK_SOURCE_LABELS: Record<AdminTaskSource, string> = {
    canvas: "画布生成",
    oneclick: "一键创作",
    commerce: "达人带货",
};

export const ADMIN_TASK_STATUS_LABELS: Record<AdminTaskStatus, string> = {
    queued: "排队中",
    running: "进行中",
    succeeded: "已完成",
    failed: "失败",
    cancelled: "已取消",
    needs_attention: "待核对",
};

export const ADMIN_SCENARIO_CATEGORIES: AdminScenarioCategory[] = ["canvas", "oneclick", "toolbox", "commerce"];

export const ADMIN_SCENARIO_CATEGORY_LABELS: Record<AdminScenarioCategory, string> = {
    canvas: "画布单步生成",
    oneclick: "四大一键创作工坊",
    toolbox: "创作工具箱",
    commerce: "达人带货项目",
};

export const ADMIN_BILLING_UNIT_LABELS: Record<AdminBillingUnit, string> = {
    per_call: "按次",
    per_sec: "按秒",
    per_min: "按分",
};

export const ADMIN_INVITE_KIND_LABELS: Record<AdminInviteCode["kind"], string> = {
    any: "通用邀请码",
    personal: "个人账号",
    enterprise: "企业入驻",
    org_member: "指定企业成员",
};

export const ADMIN_REGISTRATION_MODE_LABELS: Record<RegistrationMode, string> = {
    invite_only: "仅邀请码注册（推荐默认）",
    open: "开放自助注册",
    admin_only: "仅后台人工开户",
};

export const ADMIN_ANALYTICS_RANGE_LABELS: Record<AdminAnalyticsRange, string> = {
    today: "今日",
    "7d": "近 7 天",
    "30d": "近 30 天",
};

export const ADMIN_CAPABILITY_LABELS: Record<string, string> = {
    text: "文本",
    vision: "视觉",
    image: "生图",
    video: "视频",
    audio: "配音",
    asr: "转写",
};

export const ADMIN_CHANNEL_PROTOCOL_OPTIONS = [
    { value: "openai-compatible", label: "OpenAI 兼容协议" },
    { value: "volcengine-ark", label: "火山引擎方舟协议" },
    { value: "bailian-compatible", label: "阿里百炼兼容协议" },
];

export const ADMIN_STAGE_KIND_LABELS: Record<string, string> = {
    text: "文本",
    vision: "视觉",
    image: "图像",
    video: "视频",
    audio: "音频",
};

/** 业务阶段兜底目录（与后端 StageDefinitions 对齐，含 voice_transcribe）。 */
export const ADMIN_STAGE_FALLBACKS = [
    { stage: "drama_draft", label: "短剧初稿", kind: "text" },
    { stage: "drama_review", label: "短剧审稿", kind: "text" },
    { stage: "drama_rewrite", label: "短剧修订", kind: "text" },
    { stage: "skit_draft", label: "小剧场创意", kind: "text" },
    { stage: "skit_review", label: "小剧场复核", kind: "text" },
    { stage: "general_text", label: "其他文字生成", kind: "text" },
    { stage: "vision", label: "图片识别", kind: "vision" },
    { stage: "image_generate", label: "文生图", kind: "image" },
    { stage: "image_edit", label: "参考图编辑", kind: "image" },
    { stage: "video_generate", label: "视频生成", kind: "video" },
    { stage: "voice_generate", label: "语音生成", kind: "audio" },
    { stage: "voice_transcribe", label: "语音转写", kind: "audio" },
    { stage: "video_edit", label: "视频编辑", kind: "video" },
    { stage: "lip_sync", label: "口型同步", kind: "video" },
    { stage: "motion_transfer", label: "动作迁移", kind: "video" },
] as const;

export function formatAccountType(accountType: string): string {
    if (!accountType) return "—";
    return ADMIN_ACCOUNT_TYPE_LABELS[accountType as AdminAccountType] ?? accountType;
}

export function formatStageLabel(stage: string): string {
    if (!stage) return "—";
    return ADMIN_STAGE_FALLBACKS.find((item) => item.stage === stage)?.label ?? stage;
}

function pad2(value: number): string {
    return String(value).padStart(2, "0");
}

export function formatDateTime(value?: string | null): string {
    if (!value) return "—";
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return "—";
    return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${pad2(date.getHours())}:${pad2(date.getMinutes())}`;
}

export function formatNumber(value?: number | null): string {
    if (typeof value !== "number" || !Number.isFinite(value)) return "—";
    const rounded = Math.round(value);
    const sign = rounded < 0 ? "-" : "";
    return `${sign}${String(Math.abs(rounded)).replace(/\B(?=(\d{3})+(?!\d))/g, ",")}`;
}

export function formatCredits(value?: number | null): string {
    return formatNumber(value);
}

export function formatSignedCredits(delta: number): string {
    if (!Number.isFinite(delta)) return "—";
    return `${delta > 0 ? "+" : ""}${formatNumber(delta)}`;
}

export function formatYuanFromFen(fen?: number | null): string {
    if (typeof fen !== "number" || !Number.isFinite(fen)) return "—";
    const sign = fen < 0 ? "-" : "";
    return `${sign}¥${(Math.abs(fen) / 100).toFixed(2)}`;
}

export function formatPercent(value?: number | null, digits = 1): string {
    if (typeof value !== "number" || !Number.isFinite(value)) return "—";
    return `${value.toFixed(digits)}%`;
}

export function formatDiscountBps(bps?: number | null): string {
    if (typeof bps !== "number" || !Number.isFinite(bps) || bps <= 0) return "—";
    if (bps >= 10000) return "原价（无折扣）";
    const zhe = bps / 1000;
    return `${Number.isInteger(zhe) ? String(zhe) : zhe.toFixed(1)} 折`;
}

export function formatMultiplierBps(bps?: number | null): string {
    if (typeof bps !== "number" || !Number.isFinite(bps) || bps <= 0) return "—";
    const value = bps / 10000;
    return `${value.toFixed(2).replace(/\.?0+$/, "")}×`;
}

export function formatDurationSec(seconds?: number | null): string {
    if (typeof seconds !== "number" || !Number.isFinite(seconds) || seconds < 0) return "—";
    const total = Math.round(seconds);
    if (total < 60) return `${total} 秒`;
    const minutes = Math.floor(total / 60);
    const remain = total % 60;
    if (minutes < 60) return remain ? `${minutes} 分 ${remain} 秒` : `${minutes} 分钟`;
    const hours = Math.floor(minutes / 60);
    const restMinutes = minutes % 60;
    return restMinutes ? `${hours} 小时 ${restMinutes} 分` : `${hours} 小时`;
}

export function formatRegisterSource(source: string): string {
    switch (source) {
        case "admin_created":
            return "后台开户";
        case "invite_code":
        case "invite":
        case "invite_register":
            return "邀请码注册";
        case "open":
        case "self_register":
        case "register":
            return "自助注册";
        case "seed":
        case "import":
            return "历史导入";
        case "":
            return "—";
        default:
            return source;
    }
}

export function formatTaskStatus(status: AdminTaskStatus): string {
    return ADMIN_TASK_STATUS_LABELS[status] ?? status;
}

export function formatTaskSource(source: AdminTaskSource): string {
    return ADMIN_TASK_SOURCE_LABELS[source] ?? source;
}

export function formatCapability(capability: string): string {
    return ADMIN_CAPABILITY_LABELS[capability] ?? capability;
}

export function formatInviteKind(kind: string): string {
    return ADMIN_INVITE_KIND_LABELS[kind as AdminInviteCode["kind"]] ?? kind;
}

export function formatBillingUnit(unit: string): string {
    return ADMIN_BILLING_UNIT_LABELS[unit as AdminBillingUnit] ?? unit;
}

/** 与后端 scenarioGrossMarginPct 保持同一口径：营收按积分汇率折算为分，保留 2 位小数。 */
export function computeGrossMarginPct(credits: number, costFen: number, creditYuanRate: number): number {
    if (!Number.isFinite(credits) || !Number.isFinite(costFen)) return 0;
    const rate = Number.isFinite(creditYuanRate) && creditYuanRate > 0 ? creditYuanRate : 10;
    if (credits <= 0) return costFen <= 0 ? 0 : -100;
    const revenueFen = (credits * 100) / rate;
    if (revenueFen <= 0) return costFen <= 0 ? 0 : -100;
    const margin = ((revenueFen - costFen) * 100) / revenueFen;
    return Math.round(margin * 100) / 100;
}

export type MarginTone = "negative" | "low" | "healthy" | "neutral";

export function evaluateMarginTone(marginPct: number, freeScenario = false): MarginTone {
    if (freeScenario) return "neutral";
    if (!Number.isFinite(marginPct) || marginPct < 0) return "negative";
    if (marginPct < 20) return "low";
    return "healthy";
}

export type TaskOverdueTone = "none" | "warning" | "danger";

export function isActiveTask(status: AdminTaskStatus): boolean {
    return status === "queued" || status === "running";
}

export function taskOverdueTone(task: Pick<AdminTaskItem, "status" | "durationSec" | "timedOut">): TaskOverdueTone {
    if (task.timedOut) return "danger";
    if (isActiveTask(task.status) && task.durationSec > 300) return "warning";
    return "none";
}

export function taskStatusTone(status: AdminTaskStatus): "success" | "warning" | "error" | "info" | "neutral" {
    switch (status) {
        case "succeeded":
            return "success";
        case "running":
            return "info";
        case "queued":
            return "warning";
        case "failed":
            return "error";
        case "needs_attention":
            return "warning";
        case "cancelled":
            return "neutral";
        default:
            return "neutral";
    }
}

/** 与后端取消退款口径一致：进行中任务只退可直接退回部分，终态（含待核对）含待核对占用。 */
export function taskCancelRefundCredits(
    task: Pick<AdminTaskItem, "status" | "refundableCredits" | "inflightCredits">,
): number {
    const refundable = Number.isFinite(task.refundableCredits) ? task.refundableCredits : 0;
    const inflight = Number.isFinite(task.inflightCredits) ? task.inflightCredits : 0;
    return isActiveTask(task.status) ? refundable : refundable + inflight;
}

export function inviteCodeStatus(
    code: AdminInviteCode,
    nowMs = Date.now(),
): { label: string; tone: "success" | "warning" | "error" | "neutral" } {
    if (code.disabled) return { label: "已停用", tone: "neutral" };
    if (code.expiresAt && new Date(code.expiresAt).getTime() <= nowMs) return { label: "已过期", tone: "error" };
    if (code.usedCount >= code.maxUses) return { label: "已用尽", tone: "warning" };
    return { label: "可用", tone: "success" };
}

export function generateOperationId(prefix = "admin"): string {
    const randomPart =
        typeof crypto !== "undefined" && typeof crypto.randomUUID === "function"
            ? crypto.randomUUID().replace(/-/g, "")
            : `${Date.now().toString(36)}${Math.random().toString(36).slice(2, 14)}`;
    return `${prefix}_${randomPart}`.replace(/[^A-Za-z0-9_-]/g, "").slice(0, 64);
}

export function generateStrongPassword(length = 16): string {
    const size = Math.max(12, Math.floor(length));
    const groups = ["ABCDEFGHJKLMNPQRSTUVWXYZ", "abcdefghijkmnopqrstuvwxyz", "23456789", "!@#$%^&*-_=+"];
    const all = groups.join("");
    const bytes = new Uint8Array(size);
    if (typeof crypto !== "undefined" && typeof crypto.getRandomValues === "function") {
        crypto.getRandomValues(bytes);
    } else {
        for (let index = 0; index < size; index++) bytes[index] = Math.floor(Math.random() * 256);
    }
    const chars: string[] = groups.map((group, index) => group[bytes[index] % group.length]);
    for (let index = groups.length; index < size; index++) chars.push(all[bytes[index % bytes.length] % all.length]);
    for (let index = chars.length - 1; index > 0; index--) {
        const swapIndex = bytes[index % bytes.length] % (index + 1);
        const current = chars[index];
        chars[index] = chars[swapIndex];
        chars[swapIndex] = current;
    }
    return chars.slice(0, size).join("");
}

export function isAbortError(error: unknown): boolean {
    if (!error || typeof error !== "object") return false;
    const candidate = error as { name?: string; code?: string };
    return candidate.name === "AbortError" || candidate.name === "CanceledError" || candidate.code === "ERR_CANCELED";
}

export function isForbiddenError(error: unknown): boolean {
    if (error instanceof ApiError) {
        return (
            error.reason === "forbidden" ||
            error.reason === "admin_forbidden" ||
            error.status === 403 ||
            error.code === 403 ||
            error.code === 40301
        );
    }
    if (error && typeof error === "object") {
        const candidate = error as { status?: number; code?: number; reason?: string; response?: { status?: number } };
        return (
            candidate.status === 403 ||
            candidate.code === 403 ||
            candidate.code === 40301 ||
            candidate.reason === "forbidden" ||
            candidate.reason === "admin_forbidden" ||
            candidate.response?.status === 403
        );
    }
    return false;
}

export function adminErrorMessage(error: unknown, fallback: string): string {
    if (isForbiddenError(error)) return "仅平台运营管理员可访问";
    if (error instanceof ApiError && error.message) return error.message;
    return fallback;
}

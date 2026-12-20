import { ChevronRight, FileText, Link2, Loader2, Sparkles, Upload } from "lucide-react";
import { useRef, useState, type ChangeEvent } from "react";

import { Callout } from "@/components/ui/product/callout";
import { resourceFileUrl } from "@/services/api/resources";
import { useStageRequest } from "./commerce-stage-hooks";
import {
    cloneProfileDefaults,
    COMMERCE_INPUT_CLASS,
    COMMERCE_PRIMARY_BUTTON_CLASS,
    COMMERCE_SECONDARY_BUTTON_CLASS,
    COMMERCE_TEXTAREA_CLASS,
    commerceErrorMessage,
    feishuFetchErrorText,
    formatCount,
    formatPrice,
    joinListInput,
    splitListInput,
    type CommerceStageProps,
} from "./commerce-workbench-shared";
import {
    importFeishuDocForProject,
    parseGoodsForProject,
    readBriefTextFile,
    saveBriefArchiveForProject,
} from "./commerce-workbench-actions";

type Feedback = { tone: "info" | "success" | "warning" | "error"; text: string };

function goodsGalleryUrls(project: CommerceStageProps["project"]): Array<{ key: string; src: string }> {
    const goods = project.goods;
    if (!goods) return [];
    const seen = new Set<string>();
    const result: Array<{ key: string; src: string }> = [];
    for (const id of goods.importedImageResourceIds ?? []) {
        const key = id.trim();
        if (!key || seen.has(key)) continue;
        seen.add(key);
        result.push({ key: `res-${key}`, src: resourceFileUrl(key) });
    }
    for (const url of [...(goods.images ?? []), ...(goods.detailImages ?? [])]) {
        const key = (url ?? "").trim();
        if (!key || seen.has(key)) continue;
        seen.add(key);
        result.push({ key: `url-${key}`, src: key });
    }
    return result.slice(0, 10);
}

export function CommerceStageInput({ project, onProjectChange, onNext }: CommerceStageProps) {
    const { track } = useStageRequest();
    const [shareText, setShareText] = useState(project.shareText ?? "");
    const [feishuUrl, setFeishuUrl] = useState(project.feishuUrl ?? "");
    const [briefText, setBriefText] = useState(project.briefText ?? "");
    const initialProfile = cloneProfileDefaults(project.profile);
    const [editedProductName, setEditedProductName] = useState<string>();
    const [targetAudience, setTargetAudience] = useState(initialProfile.targetAudience);
    const [coreSellingPoints, setCoreSellingPoints] = useState(joinListInput(initialProfile.coreSellingPoints));
    const [promoMechanism, setPromoMechanism] = useState(initialProfile.promoMechanism);
    const [creatorPersona, setCreatorPersona] = useState(initialProfile.creatorPersona);
    const [avoidWords, setAvoidWords] = useState(joinListInput(initialProfile.avoidWords));
    const [busy, setBusy] = useState("");
    const [feedback, setFeedback] = useState<Feedback | null>(null);
    const fileInputRef = useRef<HTMLInputElement>(null);

    const goods = project.goods;
    const productName = editedProductName ?? (initialProfile.productName.trim() || goods?.shortTitle?.trim() || goods?.title?.trim() || "");
    const gallery = goodsGalleryUrls(project);

    function buildProfilePayload() {
        return {
            productName: productName.trim() || goods?.title?.trim() || "",
            targetAudience: targetAudience.trim(),
            coreSellingPoints: splitListInput(coreSellingPoints),
            promoMechanism: promoMechanism.trim(),
            creatorPersona: creatorPersona.trim(),
            avoidWords: splitListInput(avoidWords),
        };
    }

    async function handleParseGoods() {
        if (busy) return;
        setBusy("parse-goods");
        setFeedback(null);
        try {
            const result = await track((signal) => parseGoodsForProject(project.id, shareText, signal));
            if (result.aborted) return;
            onProjectChange(result.value);
            if (!editedProductName?.trim()) setEditedProductName(undefined);
            if (result.value.goods?.partial) {
                setFeedback({
                    tone: "warning",
                    text: result.value.goods.notice?.trim() || "商品信息仅解析到部分字段，可补齐 Brief 后继续。",
                });
            } else {
                setFeedback({ tone: "success", text: "商品信息已解析并入库。" });
            }
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "商品解析失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    async function handleFetchFeishu() {
        if (busy) return;
        setBusy("fetch-feishu");
        setFeedback(null);
        try {
            const result = await track((signal) => importFeishuDocForProject(project.id, feishuUrl, signal));
            if (result.aborted) return;
            onProjectChange(result.value);
            if (typeof result.value.briefText === "string" && result.value.briefText.trim()) {
                setBriefText(result.value.briefText);
            }
            setFeedback({ tone: "success", text: "已抓取公开飞书文档并填充沟通 Brief。" });
        } catch (error) {
            setFeedback({ tone: "error", text: feishuFetchErrorText(error) });
        } finally {
            setBusy("");
        }
    }

    async function handleImportLocalFile(event: ChangeEvent<HTMLInputElement>) {
        const file = event.target.files?.[0];
        event.target.value = "";
        if (!file || busy) return;
        setBusy("read-file");
        setFeedback(null);
        try {
            const text = await readBriefTextFile(file);
            setBriefText(text);
            setFeedback({ tone: "success", text: `已导入本地文档「${file.name}」。` });
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "本地文档读取失败，请确认文件为 .md 或 .txt。") });
        } finally {
            setBusy("");
        }
    }

    async function saveBrief(): Promise<boolean> {
        const result = await track((signal) =>
            saveBriefArchiveForProject(
                project.id,
                {
                    title: project.title,
                    productId: project.productId,
                    feishuUrl: feishuUrl.trim(),
                    briefText: briefText.trim(),
                    profile: buildProfilePayload(),
                },
                signal,
            ),
        );
        if (result.aborted) return false;
        onProjectChange(result.value);
        return true;
    }

    async function handleSaveArchive() {
        if (busy) return;
        setBusy("save-brief");
        setFeedback(null);
        try {
            const saved = await saveBrief();
            if (saved) setFeedback({ tone: "success", text: "项目档案已保存。" });
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "档案保存失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    async function handleNext() {
        if (busy) return;
        setBusy("next-stage");
        setFeedback(null);
        try {
            const saved = await saveBrief();
            if (!saved) return;
            onNext();
        } catch (error) {
            setFeedback({ tone: "error", text: commerceErrorMessage(error, "档案保存失败，请稍后重试。") });
        } finally {
            setBusy("");
        }
    }

    return (
        <div className="space-y-4">
            {feedback ? (
                <Callout tone={feedback.tone} onClose={() => setFeedback(null)}>
                    <span role="status" aria-live="polite">
                        {feedback.text}
                    </span>
                </Callout>
            ) : null}

            <div className="grid grid-cols-1 items-start gap-4 xl:grid-cols-2">
                <section className="space-y-4 rounded-xl border border-border bg-surface p-4 sm:p-5">
                    <div>
                        <h2 className="text-[var(--fs-heading)] font-semibold text-foreground">抖音商品解析</h2>
                        <p className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">
                            粘贴抖音分享文案、视频/商品链接或商品 ID，一键解析主图、价格、SKU 与服务标签。
                        </p>
                    </div>

                    <div className="space-y-2">
                        <label htmlFor="commerce-share-text" className="block text-[var(--fs-caption)] font-medium text-foreground">
                            商品分享文案 / 链接 / 商品 ID
                        </label>
                        <textarea
                            id="commerce-share-text"
                            rows={4}
                            value={shareText}
                            onChange={(event) => setShareText(event.target.value)}
                            placeholder="例如：复制打开抖音，看看【XX好物】的商品…… https://v.douyin.com/xxxx/"
                            className={COMMERCE_TEXTAREA_CLASS}
                            disabled={Boolean(busy)}
                        />
                        <button
                            type="button"
                            onClick={() => void handleParseGoods()}
                            disabled={Boolean(busy) || !shareText.trim()}
                            className={COMMERCE_PRIMARY_BUTTON_CLASS}
                        >
                            {busy === "parse-goods" ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : <Sparkles className="size-3.5" aria-hidden />}
                            {busy === "parse-goods" ? "解析中…" : "一键解析商品信息"}
                        </button>
                    </div>

                    {goods ? (
                        <div className="space-y-4 rounded-lg border border-border bg-surface-secondary p-3.5">
                            {goods.partial ? (
                                <Callout tone="warning" title="商品信息部分解析">
                                    {goods.notice?.trim() || "部分字段未返回，可刷新重试或直接在 Brief 中补充。"}
                                </Callout>
                            ) : null}

                            {gallery.length > 0 ? (
                                <div className="grid grid-cols-4 gap-2 sm:grid-cols-5">
                                    {gallery.map((image) => (
                                        <div key={image.key} className="overflow-hidden rounded-lg border border-border bg-background">
                                            <img
                                                src={image.src}
                                                alt="商品主图"
                                                loading="lazy"
                                                decoding="async"
                                                className="aspect-square h-full w-full object-cover"
                                            />
                                        </div>
                                    ))}
                                </div>
                            ) : (
                                <p className="text-[var(--fs-caption)] text-muted-foreground">暂无可展示的商品主图。</p>
                            )}

                            <div className="space-y-1.5">
                                <h3 className="text-[var(--fs-body)] font-medium text-foreground">{goods.title || "未命名商品"}</h3>
                                {goods.shortTitle ? (
                                    <p className="text-[var(--fs-caption)] text-muted-foreground">简称：{goods.shortTitle}</p>
                                ) : null}
                                <div className="flex flex-wrap items-center gap-2 text-[var(--fs-caption)] tabular-nums">
                                    <span className="font-semibold text-status-error">{formatPrice(goods.price)}</span>
                                    <span className="text-muted-foreground line-through">{formatPrice(goods.originalPrice)}</span>
                                    <span className="text-muted-foreground">已售 {formatCount(goods.sold)}</span>
                                    <span className="text-muted-foreground">评价 {formatCount(goods.commentCount)}</span>
                                    {goods.category ? (
                                        <span className="rounded-md border border-border bg-surface px-1.5 py-0.5 text-foreground">{goods.category}</span>
                                    ) : null}
                                </div>
                                {goods.shopName || goods.shopScore > 0 ? (
                                    <p className="text-[var(--fs-caption)] text-muted-foreground">
                                        店铺：{goods.shopName || "—"}
                                        {goods.shopScore > 0 ? ` · 评分 ${goods.shopScore}` : ""}
                                        {goods.authorName ? ` · 达人 ${goods.authorName}` : ""}
                                    </p>
                                ) : null}
                            </div>

                            {goods.commentTags.length > 0 ? (
                                <div className="flex flex-wrap gap-1.5">
                                    {goods.commentTags.map((tag) => (
                                        <span key={tag} className="rounded-md border border-border bg-surface px-1.5 py-0.5 text-[var(--fs-caption)] text-muted-foreground">
                                            {tag}
                                        </span>
                                    ))}
                                </div>
                            ) : null}

                            {goods.services.length > 0 || goods.logistics.length > 0 ? (
                                <div className="space-y-1.5 text-[var(--fs-caption)] text-muted-foreground">
                                    {goods.services.length > 0 ? (
                                        <p>
                                            <span className="font-medium text-foreground">服务保障：</span>
                                            {goods.services.join(" · ")}
                                        </p>
                                    ) : null}
                                    {goods.logistics.length > 0 ? (
                                        <p>
                                            <span className="font-medium text-foreground">物流：</span>
                                            {goods.logistics.join(" · ")}
                                        </p>
                                    ) : null}
                                </div>
                            ) : null}

                            {Object.keys(goods.attributes ?? {}).length > 0 ? (
                                <dl className="grid grid-cols-1 gap-1.5 text-[var(--fs-caption)] sm:grid-cols-2">
                                    {Object.entries(goods.attributes).map(([key, values]) => (
                                        <div key={key} className="min-w-0 rounded-md border border-border bg-surface px-2 py-1.5">
                                            <dt className="font-medium text-foreground">{key}</dt>
                                            <dd className="mt-0.5 break-words text-muted-foreground">{(values ?? []).join(" / ") || "—"}</dd>
                                        </div>
                                    ))}
                                </dl>
                            ) : null}

                            {goods.skus.length > 0 ? (
                                <div className="space-y-1.5">
                                    <h4 className="text-[var(--fs-caption)] font-medium text-foreground">SKU 规格（{goods.skus.length}）</h4>
                                    <ul className="max-h-40 space-y-1 overflow-y-auto rounded-lg border border-border bg-surface p-2">
                                        {goods.skus.map((sku) => (
                                            <li key={sku.skuId || sku.name} className="flex items-center justify-between gap-2 text-[var(--fs-caption)]">
                                                <span className="min-w-0 truncate text-foreground" title={sku.name}>
                                                    {sku.name || "默认规格"}
                                                </span>
                                                <span className="shrink-0 tabular-nums text-muted-foreground">
                                                    {sku.dealPrice > 0 ? formatPrice(sku.dealPrice) : formatPrice(sku.price)}
                                                    {sku.price > 0 && sku.dealPrice > 0 && sku.price !== sku.dealPrice ? (
                                                        <span className="ml-1 line-through">{formatPrice(sku.price)}</span>
                                                    ) : null}
                                                </span>
                                            </li>
                                        ))}
                                    </ul>
                                </div>
                            ) : null}

                            {goods.videoDesc ? (
                                <p className="rounded-lg border border-border bg-surface px-3 py-2 text-[var(--fs-caption)] leading-relaxed text-muted-foreground">
                                    {goods.videoDesc}
                                </p>
                            ) : null}
                        </div>
                    ) : (
                        <div className="flex items-center gap-2 rounded-lg border border-dashed border-border px-3 py-6 text-[var(--fs-caption)] text-muted-foreground">
                            <Link2 className="size-4 shrink-0" aria-hidden />
                            没有商品链接或解析失败时，可以直接填写 Brief、商品名称或核心卖点来生成脚本。
                        </div>
                    )}
                </section>

                <section className="space-y-4 rounded-xl border border-border bg-surface p-4 sm:p-5">
                    <div>
                        <h2 className="text-[var(--fs-heading)] font-semibold text-foreground">飞书文档 &amp; Brief 档案</h2>
                        <p id="commerce-brief-help" className="mt-0.5 text-[var(--fs-caption)] text-muted-foreground">
                            可以直接填写，也可以从飞书或本地文档导入。请写明商品卖点、价格和拍摄要求，方便核对脚本。
                        </p>
                    </div>

                    <div className="space-y-2">
                        <label htmlFor="commerce-feishu-url" className="block text-[var(--fs-caption)] font-medium text-foreground">
                            公开飞书文档链接
                        </label>
                        <div className="flex flex-col gap-2 sm:flex-row">
                            <input
                                id="commerce-feishu-url"
                                type="url"
                                value={feishuUrl}
                                onChange={(event) => setFeishuUrl(event.target.value)}
                                placeholder="https://xxx.feishu.cn/docx/..."
                                className={COMMERCE_INPUT_CLASS}
                                disabled={Boolean(busy)}
                            />
                            <button
                                type="button"
                                onClick={() => void handleFetchFeishu()}
                                disabled={Boolean(busy) || !feishuUrl.trim()}
                                className={`${COMMERCE_SECONDARY_BUTTON_CLASS} shrink-0 justify-center`}
                            >
                                {busy === "fetch-feishu" ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : <FileText className="size-3.5" aria-hidden />}
                                {busy === "fetch-feishu" ? "抓取中…" : "一键抓取公开飞书文档"}
                            </button>
                        </div>
                    </div>

                    <div className="space-y-2">
                        <div className="flex flex-wrap items-center justify-between gap-2">
                            <label htmlFor="commerce-brief-text" className="text-[var(--fs-caption)] font-medium text-foreground">
                                沟通 Brief 正文
                            </label>
                            <input
                                ref={fileInputRef}
                                id="commerce-brief-file"
                                aria-label="导入本地 Brief 文档"
                                type="file"
                                accept=".md,.txt,text/markdown,text/plain"
                                hidden
                                disabled={Boolean(busy)}
                                onChange={(event) => void handleImportLocalFile(event)}
                            />
                            <button
                                type="button"
                                onClick={() => fileInputRef.current?.click()}
                                disabled={Boolean(busy)}
                                className={COMMERCE_SECONDARY_BUTTON_CLASS}
                            >
                                <Upload className="size-3.5" aria-hidden />
                                {busy === "read-file" ? "读取中…" : "导入本地 .md / .txt"}
                            </button>
                        </div>
                        <textarea
                            id="commerce-brief-text"
                            aria-describedby="commerce-brief-help"
                            rows={7}
                            value={briefText}
                            onChange={(event) => setBriefText(event.target.value)}
                            placeholder="粘贴或导入飞书沟通文档正文，例如品牌卖点、价格机制、交付要求与禁用词。"
                            className={COMMERCE_TEXTAREA_CLASS}
                            disabled={Boolean(busy)}
                        />
                    </div>

                    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
                        <div>
                            <label htmlFor="commerce-profile-name" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                商品名称
                            </label>
                            <input
                                id="commerce-profile-name"
                                value={productName}
                                onChange={(event) => setEditedProductName(event.target.value)}
                                placeholder="输入商品名称，或使用解析到的标题"
                                className={COMMERCE_INPUT_CLASS}
                                disabled={Boolean(busy)}
                            />
                        </div>
                        <div>
                            <label htmlFor="commerce-profile-audience" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                目标人群
                            </label>
                            <input
                                id="commerce-profile-audience"
                                value={targetAudience}
                                onChange={(event) => setTargetAudience(event.target.value)}
                                placeholder="例如：25–35 岁通勤油皮女生"
                                className={COMMERCE_INPUT_CLASS}
                                disabled={Boolean(busy)}
                            />
                        </div>
                        <div className="sm:col-span-2">
                            <label htmlFor="commerce-profile-points" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                核心卖点（每行一条）
                            </label>
                            <textarea
                                id="commerce-profile-points"
                                rows={3}
                                value={coreSellingPoints}
                                onChange={(event) => setCoreSellingPoints(event.target.value)}
                                placeholder={"控油持妆 12 小时\n不闷痘不假白"}
                                className={COMMERCE_TEXTAREA_CLASS}
                                disabled={Boolean(busy)}
                            />
                        </div>
                        <div>
                            <label htmlFor="commerce-profile-promo" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                必提机制 / 价格
                            </label>
                            <input
                                id="commerce-profile-promo"
                                value={promoMechanism}
                                onChange={(event) => setPromoMechanism(event.target.value)}
                                placeholder="例如：到手价 59 元，赠替换芯"
                                className={COMMERCE_INPUT_CLASS}
                                disabled={Boolean(busy)}
                            />
                        </div>
                        <div>
                            <label htmlFor="commerce-profile-persona" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                达人人设
                            </label>
                            <input
                                id="commerce-profile-persona"
                                value={creatorPersona}
                                onChange={(event) => setCreatorPersona(event.target.value)}
                                placeholder="例如：真实测评的职场姐姐"
                                className={COMMERCE_INPUT_CLASS}
                                disabled={Boolean(busy)}
                            />
                        </div>
                        <div className="sm:col-span-2">
                            <label htmlFor="commerce-profile-avoid" className="mb-1.5 block text-[var(--fs-caption)] font-medium text-foreground">
                                禁用词（每行一条）
                            </label>
                            <textarea
                                id="commerce-profile-avoid"
                                rows={2}
                                value={avoidWords}
                                onChange={(event) => setAvoidWords(event.target.value)}
                                placeholder={"最\n第一\n根治"}
                                className={COMMERCE_TEXTAREA_CLASS}
                                disabled={Boolean(busy)}
                            />
                        </div>
                    </div>

                    <div className="flex flex-wrap items-center justify-end gap-2 border-t border-border pt-3">
                        <button
                            type="button"
                            onClick={() => void handleSaveArchive()}
                            disabled={Boolean(busy)}
                            className={COMMERCE_SECONDARY_BUTTON_CLASS}
                        >
                            {busy === "save-brief" ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : null}
                            保存档案
                        </button>
                        <button
                            type="button"
                            onClick={() => void handleNext()}
                            disabled={Boolean(busy)}
                            className={COMMERCE_PRIMARY_BUTTON_CLASS}
                        >
                            {busy === "next-stage" ? <Loader2 className="size-3.5 animate-spin" aria-hidden /> : null}
                            下一步：AI 生成脚本矩阵与拍摄指引
                            <ChevronRight className="size-3.5" aria-hidden />
                        </button>
                    </div>
                </section>
            </div>
        </div>
    );
}

export default CommerceStageInput;

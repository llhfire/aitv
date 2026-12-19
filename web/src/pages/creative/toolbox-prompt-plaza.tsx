import { Button } from "antd";
import { ArrowRight, Copy, SearchX } from "lucide-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";

import { EmptyState } from "@/components/ui/product/empty-state";
import { cn } from "@/lib/utils";
import {
    filterPromptTemplates,
    PROMPT_PLAZA_CATEGORIES,
    PROMPT_PLAZA_TEMPLATES,
    type PromptPlazaCategory,
} from "./prompt-plaza-data";
import { TOOLBOX_INPUT_CLASS, useToolboxCopy } from "./toolbox-panel-shared";

export function PromptPlazaPanel() {
    const copy = useToolboxCopy();
    const [category, setCategory] = useState<PromptPlazaCategory>("全部");
    const [keyword, setKeyword] = useState("");
    const filtered = useMemo(
        () => filterPromptTemplates(PROMPT_PLAZA_TEMPLATES, category, keyword),
        [category, keyword],
    );

    return (
        <section className="space-y-4">
            <div className="space-y-3 rounded-xl border border-border bg-surface p-4">
                <div className="flex flex-wrap items-center gap-1.5" role="group" aria-label="提示词分类">
                    {PROMPT_PLAZA_CATEGORIES.map((item) => (
                        <button
                            key={item}
                            type="button"
                            aria-pressed={category === item}
                            onClick={() => setCategory(item)}
                            className={cn(
                                "rounded-lg border px-2.5 py-1.5 text-[var(--fs-caption)] font-medium transition-colors",
                                category === item
                                    ? "border-primary bg-primary/10 text-primary"
                                    : "border-border bg-surface-secondary text-foreground hover:bg-surface-hover",
                            )}
                        >
                            {item}
                        </button>
                    ))}
                </div>
                <div className="flex flex-wrap items-center justify-between gap-3">
                    <input
                        type="search"
                        value={keyword}
                        onChange={(event) => setKeyword(event.target.value)}
                        placeholder="搜索标题、场景或关键词"
                        aria-label="搜索提示词"
                        className={cn(TOOLBOX_INPUT_CLASS, "sm:max-w-sm")}
                    />
                    <span className="text-[var(--fs-caption)] tabular-nums text-muted-foreground">
                        共 {filtered.length} 条提示词
                    </span>
                </div>
            </div>

            {filtered.length > 0 ? (
                <div className="grid grid-cols-1 gap-4 md:grid-cols-2 xl:grid-cols-3">
                    {filtered.map((template) => (
                        <article key={template.id} className="flex flex-col gap-3 rounded-xl border border-border bg-surface p-4">
                            <div className="min-w-0">
                                <span className="inline-flex rounded-full bg-surface-secondary px-2 py-0.5 text-[var(--fs-caption)] text-muted-foreground">
                                    {template.category}
                                </span>
                                <h3 className="mt-2 text-[var(--fs-body)] font-semibold text-foreground">{template.title}</h3>
                                <p className="mt-1 text-[var(--fs-caption)] leading-relaxed text-muted-foreground">{template.summary}</p>
                            </div>
                            <div className="flex flex-wrap gap-1.5">
                                {template.tags.map((tag) => (
                                    <span key={tag} className="rounded-md bg-surface-secondary px-1.5 py-0.5 text-[var(--fs-caption)] text-muted-foreground">
                                        #{tag}
                                    </span>
                                ))}
                            </div>
                            <p className="whitespace-pre-wrap rounded-lg border border-border bg-surface-secondary p-3 text-[var(--fs-caption)] leading-relaxed text-foreground">
                                {template.prompt}
                            </p>
                            <div className="mt-auto flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3">
                                <Button
                                    size="small"
                                    icon={<Copy className="size-3.5" />}
                                    onClick={() => void copy(template.prompt, "提示词已复制")}
                                >
                                    复制提示词
                                </Button>
                                <Link
                                    to={template.targetRoute.startsWith("/studio/") ? `${template.targetRoute}/new` : template.targetRoute}
                                    className="inline-flex items-center gap-1 rounded-lg bg-primary px-2.5 py-1.5 text-[var(--fs-caption)] font-medium text-primary-foreground transition-opacity hover:opacity-90"
                                >
                                    去创作
                                    <ArrowRight className="size-3.5" />
                                </Link>
                            </div>
                        </article>
                    ))}
                </div>
            ) : (
                <EmptyState
                    icon={SearchX}
                    title="没有匹配的提示词"
                    description="换个关键词，或切换分类查看其他模板。"
                    action={
                        <Button
                            size="small"
                            onClick={() => {
                                setKeyword("");
                                setCategory("全部");
                            }}
                        >
                            清空筛选
                        </Button>
                    }
                />
            )}
        </section>
    );
}

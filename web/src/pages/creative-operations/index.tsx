import { useCallback, useEffect, useState } from "react";
import { ShieldAlert } from "lucide-react";

import { PageHeader, WorkspacePage } from "@/components/layout/workspace-page";
import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Callout, type CalloutTone } from "@/components/ui/product/callout";
import { EmptyState } from "@/components/ui/product/empty-state";
import {
    creativeOperations,
    type Account,
    type OperationRecord,
    type Price,
    type Stage,
} from "@/services/api/creative-operations";
import { useUserStore } from "@/stores/use-user-store";
import { AccountsSection } from "./accounts-section";
import { DataSection } from "./data-section";
import { ModelsSection } from "./models-section";
import type { Grant, LoadState } from "./shared";

type OpsTab = "accounts" | "models" | "data";
type Notice = { text: string; tone: CalloutTone };

export default function CreativeOperationsPage() {
    const user = useUserStore((state) => state.user);
    const [tab, setTab] = useState<OpsTab>("accounts");
    const [models, setModels] = useState<Stage[]>([]);
    const [prices, setPrices] = useState<Price[]>([]);
    const [accounts, setAccounts] = useState<Account[]>([]);
    const [accountPage, setAccountPage] = useState(1);
    const [accountTotal, setAccountTotal] = useState(0);
    const [rows, setRows] = useState<OperationRecord[]>([]);
    const [dataPage, setDataPage] = useState(1);
    const [total, setTotal] = useState(0);
    const [category, setCategory] = useState("jobs");
    const [owner, setOwner] = useState("");
    const [busy, setBusy] = useState(false);
    const [notice, setNotice] = useState<Notice | null>(null);
    const [pending, setPending] = useState<Grant | null>(null);
    const [loadState, setLoadState] = useState<LoadState>("loading");
    const pendingKey = `creative-ops-grant:${user?.id || ""}`;

    const notify = useCallback((text: string, tone: CalloutTone) => {
        setNotice({ text, tone });
    }, []);

    useEffect(() => {
        if (!user?.id) return;
        try {
            const raw = sessionStorage.getItem(pendingKey);
            setPending(raw ? (JSON.parse(raw) as Grant) : null);
        } catch {
            notify("无法读取上次积分操作，请联系运营核对。", "warning");
        }
    }, [pendingKey, user?.id, notify]);

    const refresh = useCallback(async () => {
        const [configuration, accountResult, dataResult] = await Promise.all([
            creativeOperations.models(),
            creativeOperations.accounts(accountPage),
            creativeOperations.data(category, owner, "", dataPage),
        ]);
        setModels(configuration.models || []);
        setPrices(configuration.prices || []);
        setAccounts(accountResult.accounts || []);
        setAccountTotal(accountResult.total);
        setRows(dataResult.rows || []);
        setTotal(dataResult.total);
    }, [accountPage, category, dataPage, owner]);

    useEffect(() => {
        if (user?.role !== "admin") return;
        setLoadState("loading");
        refresh()
            .then(() => setLoadState("ready"))
            .catch(() => {
                setLoadState("error");
                notify("运营数据读取失败，请稍后重试。", "error");
            });
    }, [refresh, user?.role, notify]);

    async function run(action: () => Promise<unknown>, success: string) {
        if (busy) return;
        setBusy(true);
        setNotice(null);
        try {
            await action();
            notify(success, "success");
            try {
                await refresh();
                setLoadState("ready");
            } catch {
                notify(`${success} 数据刷新失败，请稍后刷新。`, "warning");
            }
        } catch {
            notify("操作未能确认，请核对数据后重试。", "error");
        } finally {
            setBusy(false);
        }
    }

    async function grant(data: Grant) {
        if (busy) return;
        setBusy(true);
        setNotice(null);
        try {
            sessionStorage.setItem(pendingKey, JSON.stringify(data));
            setPending(data);
            await creativeOperations.grant(data);
            sessionStorage.removeItem(pendingKey);
            setPending(null);
            notify("积分已增加。", "success");
            try {
                await refresh();
                setLoadState("ready");
            } catch {
                notify("积分已增加，数据刷新失败，请稍后刷新。", "warning");
            }
        } catch {
            notify("积分操作结果未确认，请使用相同请求重试或联系运营核对，避免重复充值。", "error");
        } finally {
            setBusy(false);
        }
    }

    if (user?.role !== "admin") {
        return (
            <WorkspacePage>
                <PageHeader title="运营管理" />
                <div className="mt-6 rounded-xl border border-border bg-surface p-4">
                    <EmptyState
                        icon={ShieldAlert}
                        title="仅运营管理员可以访问。"
                        description="当前账号没有运营管理权限，请使用运营管理员账号登录。"
                    />
                </div>
            </WorkspacePage>
        );
    }

    return (
        <WorkspacePage>
            <PageHeader title="运营管理" description="管理账号、积分、模型配置及运营记录。" />
            <div className="mt-4 flex flex-col gap-4">
                {notice ? (
                    <Callout tone={notice.tone} onClose={() => setNotice(null)}>
                        <span role="status" aria-live="polite" aria-atomic="true">
                            {notice.text}
                        </span>
                    </Callout>
                ) : (
                    <p role="status" aria-live="polite" className="sr-only" />
                )}

                <div>
                    <SegmentedControl<OpsTab>
                        value={tab}
                        onChange={setTab}
                        ariaLabel="运营管理分区"
                        options={[
                            { value: "accounts", label: "账号与积分" },
                            { value: "models", label: "模型与阶段定价" },
                            { value: "data", label: "运营数据" },
                        ]}
                    />
                </div>

                {tab === "accounts" ? (
                    <AccountsSection
                        accounts={accounts}
                        accountPage={accountPage}
                        accountTotal={accountTotal}
                        loadState={loadState}
                        busy={busy}
                        pending={pending}
                        onAccountPageChange={setAccountPage}
                        onRun={(action, success) => void run(action, success)}
                        onGrant={(data) => void grant(data)}
                        onUnsupported={() => notify("当前环境不支持安全操作。", "error")}
                    />
                ) : null}

                {tab === "models" ? (
                    <ModelsSection
                        models={models}
                        prices={prices}
                        loadState={loadState}
                        busy={busy}
                        onRun={(action, success) => void run(action, success)}
                    />
                ) : null}

                {tab === "data" ? (
                    <DataSection
                        rows={rows}
                        dataPage={dataPage}
                        total={total}
                        loadState={loadState}
                        onFilter={(nextCategory, nextOwner) => {
                            setCategory(nextCategory);
                            setOwner(nextOwner);
                            setDataPage(1);
                        }}
                        onDataPageChange={setDataPage}
                    />
                ) : null}
            </div>
        </WorkspacePage>
    );
}

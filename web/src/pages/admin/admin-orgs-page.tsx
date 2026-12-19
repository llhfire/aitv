import { Button, Input, Select } from "antd";
import { Save } from "lucide-react";
import { useEffect, useState } from "react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";
import { Callout } from "@/components/ui/product/callout";
import type { AdminRegistrationSettings, RegistrationMode } from "@/services/api/creative-admin";
import { getAdminRegSettings, updateAdminRegSettings } from "@/services/api/creative-admin";

import {
    AdminField,
    AdminForbidden,
    AdminLoadingBlock,
    AdminNotice,
    AdminPage,
    AdminSection,
    freshRequestSignal,
    useAdminQuery,
    type AdminNoticePayload,
} from "./admin-shared";
import { ADMIN_REGISTRATION_MODE_LABELS, adminErrorMessage } from "./admin-utils";
import { EnterpriseApplicationsTab } from "./admin-enterprise-applications-tab";
import { InvitesListTab, OrgsListTab } from "./admin-orgs-tabs";

type OrgsTab = "orgs" | "invites" | "applications";

export default function AdminOrgsPage() {
    const [tab, setTab] = useState<OrgsTab>("orgs");
    const [notice, setNotice] = useState<AdminNoticePayload | null>(null);
    const [mode, setMode] = useState<RegistrationMode>("invite_only");
    const [bonusCredits, setBonusCredits] = useState("0");
    const [seatLimit, setSeatLimit] = useState("10");
    const [creditYuanRate, setCreditYuanRate] = useState("10");
    const [saving, setSaving] = useState(false);
    const [saveError, setSaveError] = useState("");

    const settings = useAdminQuery(
        (signal) => getAdminRegSettings(signal),
        [],
        "注册策略加载失败，请稍后重试。",
    );

    useEffect(() => {
        if (!settings.data) return;
        setMode(settings.data.mode);
        setBonusCredits(String(settings.data.defaultBonusCredits));
        setSeatLimit(String(settings.data.defaultOrgSeatLimit));
        setCreditYuanRate(String(settings.data.creditYuanRate));
    }, [settings.data]);

    async function handleSavePolicy() {
        if (saving) return;
        setSaveError("");
        const bonusNumber = Number(bonusCredits);
        if (!/^\d+$/.test(bonusCredits.trim()) || !Number.isInteger(bonusNumber) || bonusNumber < 0) {
            setSaveError("新人默认体验积分需为不小于 0 的整数。");
            return;
        }
        const seatNumber = Number(seatLimit);
        if (!/^\d+$/.test(seatLimit.trim()) || !Number.isInteger(seatNumber) || seatNumber < 1 || seatNumber > 10000) {
            setSaveError("默认企业席位上限需为 1–10000 的整数。");
            return;
        }
        const rateNumber = Number(creditYuanRate);
        if (!/^\d+$/.test(creditYuanRate.trim()) || !Number.isInteger(rateNumber) || rateNumber < 1 || rateNumber > 100000) {
            setSaveError("积分汇率需为 1–100000 的整数（1 元 = N 积分）。");
            return;
        }
        const payload: AdminRegistrationSettings = {
            mode,
            defaultBonusCredits: bonusNumber,
            defaultOrgSeatLimit: seatNumber,
            creditYuanRate: rateNumber,
        };
        setSaving(true);
        try {
            const saved = await updateAdminRegSettings(payload, freshRequestSignal());
            settings.setData(saved);
            setNotice({ tone: "success", text: "注册策略已保存并立即生效。" });
        } catch (caught) {
            setSaveError(adminErrorMessage(caught, "注册策略保存失败，请稍后重试。"));
        } finally {
            setSaving(false);
        }
    }

    if (settings.forbidden) {
        return (
            <AdminPage title="企业与邀请码" description="管理注册策略、公司企业组织、成员席位与邀请码。">
                <AdminForbidden description="当前账号不具备平台运营管理员权限，无法查看企业组织与注册策略。" />
            </AdminPage>
        );
    }

    return (
        <AdminPage title="企业与邀请码" description="管理注册策略、公司企业组织、成员席位与邀请码。">
            <AdminNotice notice={notice} onClose={() => setNotice(null)} />

            <AdminSection
                title="全站注册策略"
                description="统一控制前台注册入口、新人赠送积分、企业默认席位上限与积分汇率。"
            >
                {settings.initialLoading ? (
                    <AdminLoadingBlock label="正在加载注册策略…" />
                ) : settings.error && !settings.data ? (
                    <Callout
                        tone="error"
                        action={
                            <Button size="small" onClick={settings.reload}>
                                重试
                            </Button>
                        }
                    >
                        {settings.error}
                    </Callout>
                ) : (
                    <div className="flex flex-col gap-3">
                        <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
                            <AdminField label="注册模式" htmlFor="admin-reg-mode">
                                <Select
                                    id="admin-reg-mode"
                                    value={mode}
                                    aria-label="注册模式"
                                    options={(Object.keys(ADMIN_REGISTRATION_MODE_LABELS) as RegistrationMode[]).map((value) => ({
                                        value,
                                        label: ADMIN_REGISTRATION_MODE_LABELS[value],
                                    }))}
                                    onChange={(value) => setMode(value as RegistrationMode)}
                                />
                            </AdminField>
                            <AdminField
                                label="积分汇率（1 元 = N 积分）"
                                htmlFor="admin-reg-rate"
                                hint="用于定价毛利率与后台营收换算。"
                            >
                                <Input
                                    id="admin-reg-rate"
                                    type="number"
                                    min={1}
                                    max={100000}
                                    step={1}
                                    value={creditYuanRate}
                                    onChange={(event) => setCreditYuanRate(event.target.value)}
                                    aria-label="积分汇率"
                                />
                            </AdminField>
                            <AdminField label="新人默认体验积分" htmlFor="admin-reg-bonus">
                                <Input
                                    id="admin-reg-bonus"
                                    type="number"
                                    min={0}
                                    step={1}
                                    value={bonusCredits}
                                    onChange={(event) => setBonusCredits(event.target.value)}
                                    aria-label="新人默认体验积分"
                                />
                            </AdminField>
                            <AdminField label="默认企业席位上限" htmlFor="admin-reg-seat" hint="1–10000。">
                                <Input
                                    id="admin-reg-seat"
                                    type="number"
                                    min={1}
                                    max={10000}
                                    step={1}
                                    value={seatLimit}
                                    onChange={(event) => setSeatLimit(event.target.value)}
                                    aria-label="默认企业席位上限"
                                />
                            </AdminField>
                        </div>
                        {saveError ? <Callout tone="error">{saveError}</Callout> : null}
                        <div className="flex flex-wrap items-center gap-2">
                            <Button
                                type="primary"
                                icon={<Save className="size-4" />}
                                loading={saving}
                                disabled={saving}
                                onClick={() => void handleSavePolicy()}
                            >
                                保存注册策略
                            </Button>
                            <span className="text-[var(--fs-caption)] leading-[18px] text-muted-foreground">
                                修改后立即生效并写入审计日志。
                            </span>
                        </div>
                    </div>
                )}
            </AdminSection>

            <div>
                <SegmentedControl<OrgsTab>
                    value={tab}
                    onChange={setTab}
                    ariaLabel="企业与邀请码分区"
                    options={[
                        { value: "orgs", label: "公司企业列表" },
                        { value: "invites", label: "邀请码管理" },
                        { value: "applications", label: "企业入驻申请" },
                    ]}
                />
            </div>

            {tab === "orgs" ? (
                <OrgsListTab onNotice={setNotice} />
            ) : tab === "invites" ? (
                <InvitesListTab onNotice={setNotice} />
            ) : (
                <EnterpriseApplicationsTab onNotice={setNotice} />
            )}
        </AdminPage>
    );
}

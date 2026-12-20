import { useEffect, useState } from "react";

import { SegmentedControl } from "@/components/ui/base/segmented-control";

import type { AdminAccountItem, AdminAccountRole } from "@/services/api/creative-admin";
import { setAdminUserRole } from "@/services/api/creative-admin";

import { AdminField, AdminModal, freshRequestSignal } from "./admin-shared";
import { ADMIN_ROLE_LABELS, adminErrorMessage } from "./admin-utils";

export function UserRoleDialog({
    target,
    onClose,
    onSaved,
}: {
    target: AdminAccountItem | null;
    onClose: () => void;
    onSaved: (notice: { tone: "success"; text: string }) => void;
}) {
    const [role, setRole] = useState<AdminAccountRole>("user");
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        if (!target) return;
        setRole(target.role);
        setError("");
        setBusy(false);
    }, [target]);

    async function handleSubmit() {
        if (!target || busy) return;
        if (role === target.role) {
            setError("平台角色未发生变化。");
            return;
        }
        setBusy(true);
        setError("");
        try {
            await setAdminUserRole(target.id, { role }, freshRequestSignal());
            onSaved({ tone: "success", text: `账号 ${target.username} 的平台角色已更新为「${ADMIN_ROLE_LABELS[role]}」。` });
            onClose();
        } catch (caught) {
            setError(adminErrorMessage(caught, "平台角色修改失败，请稍后重试。"));
        } finally {
            setBusy(false);
        }
    }

    return (
        <AdminModal
            open={Boolean(target)}
            title="调整平台角色"
            onClose={onClose}
            onConfirm={() => void handleSubmit()}
            confirmText="确认调整"
            busy={busy}
            width={440}
        >
            {target ? (
                <p className="text-[var(--fs-body)] leading-[22px] text-foreground">
                    正在调整账号 <span className="font-medium">{target.username}</span> 的平台角色。推广员账号仅能访问自己的推广工作台与积分流水。
                </p>
            ) : null}
            <AdminField label="平台角色">
                <SegmentedControl<AdminAccountRole>
                    value={role}
                    onChange={setRole}
                    ariaLabel="平台角色"
                    options={[
                        { value: "user", label: ADMIN_ROLE_LABELS.user },
                        { value: "promoter", label: ADMIN_ROLE_LABELS.promoter },
                        { value: "admin", label: ADMIN_ROLE_LABELS.admin },
                    ]}
                />
            </AdminField>
            {error ? <p role="alert" className="text-[var(--fs-caption)] text-status-error">{error}</p> : null}
        </AdminModal>
    );
}

(function () {
    "use strict";

    var SLOT_LABELS = {
        live_action: "真人实拍",
        product_pip: "商品图画中画",
        ai_generated: "AI 生成",
    };
    var SECTION_LABELS = {
        hook: "开头钩子",
        intro: "产品引入",
        proof: "实测背书",
        cta: "促销收口",
    };
    var POSITION_LABELS = {
        opening_hook: "开头钩子",
        selling_point: "卖点可视化",
        proof: "卖点证明",
        promo_hook: "促销钩子",
        cta: "收尾转化",
        custom: "自定义植入",
    };
    var STYLE_LABELS = {
        anime: "动漫风",
        live_contrast: "真人强反差",
        "3d_visual": "3D 成分可视化",
        promo_hook: "强促销钩子",
        custom: "自定义风格",
    };

    var state = {
        data: null,
        activeVersionId: "",
    };

    var statusEl = document.getElementById("share-status");
    var productEl = document.getElementById("share-product");
    var plansEl = document.getElementById("share-plans");
    var tabsEl = document.getElementById("share-plan-tabs");
    var bodyEl = document.getElementById("share-plan-body");
    var titleEl = document.getElementById("share-title");
    var metaEl = document.getElementById("share-meta");
    var printEl = document.getElementById("share-print");

    function esc(value) {
        return String(value == null ? "" : value)
            .replace(/&/g, "&amp;")
            .replace(/</g, "&lt;")
            .replace(/>/g, "&gt;")
            .replace(/"/g, "&quot;")
            .replace(/'/g, "&#39;");
    }

    function text(value) {
        return typeof value === "string" ? value.trim() : "";
    }

    function number(value, fallback) {
        var num = Number(value);
        return Number.isFinite(num) ? num : fallback;
    }

    function formatTimeRange(startSec, durationSec) {
        var start = Math.max(0, Math.round(number(startSec, 0)));
        var duration = Math.max(0, Math.round(number(durationSec, 0)));
        var end = start + duration;
        function fmt(sec) {
            var m = Math.floor(sec / 60);
            var s = sec % 60;
            return (m < 10 ? "0" : "") + m + ":" + (s < 10 ? "0" : "") + s;
        }
        return fmt(start) + "-" + fmt(end);
    }

    function formatSeconds(value) {
        var num = Math.round(number(value, 0) * 10) / 10;
        return num > 0 ? num + " 秒" : "0 秒";
    }

    function formatPrice(value) {
        var num = number(value, 0);
        if (num <= 0) return "";
        return "¥" + (Math.round(num * 100) / 100);
    }

    function formatCount(value) {
        var num = number(value, 0);
        if (num >= 10000) return (Math.round((num / 10000) * 10) / 10).toLocaleString("zh-CN") + "万";
        return num.toLocaleString("zh-CN");
    }

    function slotLabel(type) {
        return SLOT_LABELS[type] || type || "未指定";
    }

    function sectionLabel(section) {
        return SECTION_LABELS[section] || section || "";
    }

    function positionLabel(position, label) {
        return text(label) || POSITION_LABELS[position] || position || "AI 植入";
    }

    function styleLabel(style, label) {
        return text(label) || STYLE_LABELS[style] || style || "AI 风格";
    }

    function copyText(value, button) {
        if (!value) return;
        var original = button ? button.textContent : "";
        function done(ok) {
            if (!button) return;
            button.textContent = ok ? "已复制" : "复制失败";
            window.setTimeout(function () {
                button.textContent = original;
            }, 1600);
        }
        if (navigator.clipboard && typeof navigator.clipboard.writeText === "function") {
            navigator.clipboard.writeText(value).then(function () { done(true); }, function () { done(false); });
            return;
        }
        try {
            var area = document.createElement("textarea");
            area.value = value;
            area.setAttribute("readonly", "");
            area.style.position = "fixed";
            area.style.opacity = "0";
            document.body.appendChild(area);
            area.select();
            var ok = document.execCommand("copy");
            document.body.removeChild(area);
            done(ok);
        } catch (error) {
            done(false);
        }
    }

    function showStatus(message, isError) {
        statusEl.hidden = false;
        statusEl.textContent = message;
        statusEl.className = "status" + (isError ? " error" : "");
    }

    function hideStatus() {
        statusEl.hidden = true;
    }

    function renderProduct(data) {
        var product = data && data.product;
        if (!product) {
            productEl.hidden = true;
            productEl.innerHTML = "";
            return;
        }
        var images = Array.isArray(product.images) ? product.images : [];
        var coverUrl = text(images[0]);
        var coverHtml = coverUrl
            ? '<img class="product-cover" src="' + esc(coverUrl) + '" alt="商品主图" loading="lazy" decoding="async">'
            : '<div class="product-cover placeholder">暂无主图</div>';
        var title = text(product.title) || text(product.shortTitle) || "未命名商品";
        var price = formatPrice(product.price);
        var original = formatPrice(product.originalPrice);
        var metaParts = [];
        if (text(product.shopName)) metaParts.push(text(product.shopName));
        if (number(product.sold, 0) > 0) metaParts.push("已售 " + formatCount(product.sold));
        if (text(product.category)) metaParts.push(text(product.category));
        var tags = [];
        (Array.isArray(product.services) ? product.services : []).forEach(function (item) {
            var value = text(item);
            if (value) tags.push('<span class="tag">' + esc(value) + "</span>");
        });
        (Array.isArray(product.skus) ? product.skus : []).slice(0, 4).forEach(function (sku) {
            if (!sku || !text(sku.name)) return;
            var skuPrice = formatPrice(sku.dealPrice || sku.price);
            tags.push('<span class="tag">' + esc(text(sku.name)) + (skuPrice ? " · " + esc(skuPrice) : "") + "</span>");
        });
        productEl.innerHTML =
            coverHtml +
            '<div class="product-info">' +
            '<div class="product-title">' + esc(title) + "</div>" +
            '<div class="product-price">' +
            (price ? "<strong>" + esc(price) + "</strong>" : "") +
            (original && original !== price ? "<del>" + esc(original) + "</del>" : "") +
            "</div>" +
            (metaParts.length ? '<div class="product-meta">' + esc(metaParts.join(" · ")) + "</div>" : "") +
            (tags.length ? '<div class="product-tags">' + tags.join("") + "</div>" : "") +
            "</div>";
        productEl.hidden = false;
    }

    function buildShotsTable(version) {
        var shots = Array.isArray(version.shots) ? version.shots : [];
        if (shots.length === 0) {
            return '<p class="empty">暂无分镜安排。</p>';
        }
        var rows = shots.map(function (shot, index) {
            var label = text(shot.shotNo) || "镜头 " + (index + 1);
            var section = sectionLabel(shot.section);
            var slotType = text(shot.slotType);
            return (
                "<tr>" +
                '<td class="nowrap"><div>' + esc(label) + "</div>" +
                (section ? '<div class="muted">' + esc(section) + "</div>" : "") +
                "</td>" +
                '<td class="nowrap"><div>' + esc(text(shot.timeRange) || formatTimeRange(0, shot.durationSec)) + "</div>" +
                '<div class="muted">' + esc(formatSeconds(shot.durationSec)) + "</div></td>" +
                '<td class="muted">' + esc(text(shot.camera) || "—") + "</td>" +
                '<td class="muted">' + esc(text(shot.action) || "—") + "</td>" +
                '<td class="spoken">' + esc(text(shot.spokenText) || "—") + "</td>" +
                '<td class="muted">' +
                esc(text(shot.overlayHint) || "—") +
                (slotType ? '<div><span class="badge ' + esc(slotType) + '">' + esc(slotLabel(slotType)) + "</span></div>" : "") +
                "</td>" +
                "</tr>"
            );
        });
        return (
            '<div class="table-wrap"><table>' +
            "<thead><tr>" +
            '<th scope="col">镜号</th><th scope="col">时间 / 时长</th><th scope="col">景别运镜</th>' +
            '<th scope="col">画面动作</th><th scope="col">口播文案</th><th scope="col">花字 / 槽位</th>' +
            "</tr></thead><tbody>" + rows.join("") + "</tbody></table></div>"
        );
    }

    function buildTimeline(version, insertionsBySlot) {
        var slots = Array.isArray(version.videoSlots) ? version.videoSlots : [];
        if (slots.length === 0) {
            return '<p class="empty">暂无视频槽位规划。</p>';
        }
        var totalDuration = slots.reduce(function (sum, slot) {
            return sum + Math.max(1, number(slot.durationSec, 1));
        }, 0);
        var aiSlots = slots.filter(function (slot) { return text(slot.slotType) === "ai_generated"; }).length;
        var legend =
            '<div class="legend" aria-label="槽位类型图例">' +
            '<span class="legend-item"><span class="legend-dot live_action"></span>真人实拍</span>' +
            '<span class="legend-item"><span class="legend-dot product_pip"></span>商品图画中画</span>' +
            '<span class="legend-item"><span class="legend-dot ai_generated"></span>AI 生成</span>' +
            "</div>";
        var summary =
            '<div class="stats">' +
            '<span class="stat">共 ' + slots.length + " 个视频槽位</span>" +
            '<span class="stat">' + (Array.isArray(version.shots) ? version.shots.length : 0) + " 个分镜槽位</span>" +
            '<span class="stat">' + aiSlots + " 个 AI 生成槽位</span>" +
            '<span class="stat">总时长约 ' + esc(formatSeconds(totalDuration)) + "</span>" +
            "</div>";
        var segments = slots.map(function (slot, index) {
            var slotType = text(slot.slotType) || "live_action";
            var duration = Math.max(1, number(slot.durationSec, 1));
            var grow = Math.max(1, Math.round((duration / totalDuration) * 100));
            var title = text(slot.title) || "槽位 " + (index + 1);
            return (
                '<div class="timeline-seg ' + esc(slotType) + '" data-grow="' + grow + '" title="' + esc(title + " · " + formatSeconds(duration)) + '">' +
                "<strong>#" + (index + 1) + " " + esc(title) + "</strong>" +
                "<span>" + esc(formatTimeRange(slot.startSec, duration)) + " · " + esc(slotLabel(slotType)) + "</span>" +
                "</div>"
            );
        });
        var cards = slots.map(function (slot, index) {
            var slotType = text(slot.slotType) || "live_action";
            var duration = Math.max(0, number(slot.durationSec, 0));
            var title = text(slot.title) || "槽位 " + (index + 1);
            var insertions = insertionsBySlot[text(slot.id)] || [];
            var insertionHtml = insertions.map(function (insertion) {
                return (
                    '<div class="slot-line"><b>AI 植入：</b>' +
                    esc(positionLabel(insertion.position, insertion.positionLabel)) + " · " +
                    esc(styleLabel(insertion.style, insertion.styleLabel)) +
                    (text(insertion.reason) ? " · " + esc(text(insertion.reason)) : "") +
                    "</div>"
                );
            }).join("");
            return (
                '<article class="slot-card ' + esc(slotType) + '">' +
                '<div class="slot-head">' +
                '<span class="slot-index">' + (index + 1) + "</span>" +
                '<span class="badge ' + esc(slotType) + '">' + esc(slotLabel(slotType)) + "</span>" +
                '<span class="slot-time">' + esc(formatTimeRange(slot.startSec, duration)) + " · " + esc(formatSeconds(duration)) + "</span>" +
                (text(slot.shotNo) ? '<span class="slot-time">对应分镜：' + esc(text(slot.shotNo)) + "</span>" : "") +
                "</div>" +
                '<div class="slot-title">' + esc(title) + "</div>" +
                (text(slot.description) ? '<div class="slot-desc">' + esc(text(slot.description)) + "</div>" : "") +
                (text(slot.spokenText) ? '<div class="slot-line"><b>口播：</b>' + esc(text(slot.spokenText)) + "</div>" : "") +
                (text(slot.overlayText) ? '<div class="slot-line"><b>花字：</b>' + esc(text(slot.overlayText)) + "</div>" : "") +
                insertionHtml +
                (slotType === "ai_generated" && text(slot.aiPrompt)
                    ? '<div class="slot-line"><b>AI 生成提示词：</b></div><pre class="prompt-box">' + esc(text(slot.aiPrompt)) + "</pre>"
                    : "") +
                "</article>"
            );
        });
        return (
            summary + legend +
            '<div class="timeline-track" role="list" aria-label="视频槽位时间轴">' + segments.join("") + "</div>" +
            '<div class="slot-list">' + cards.join("") + "</div>"
        );
    }

    function buildAIInsertions(version) {
        var insertions = Array.isArray(version.aiInsertions) ? version.aiInsertions : [];
        if (insertions.length === 0) {
            return '<p class="empty">本方案暂未规划 AI 元素植入。</p>';
        }
        var cards = insertions.map(function (insertion, index) {
            var style = text(insertion.style);
            var mediaKind = text(insertion.mediaKind) === "image" ? "图片" : "视频";
            return (
                '<article class="ai-card">' +
                '<div class="ai-head">' +
                '<span class="slot-index">' + (index + 1) + "</span>" +
                '<span class="badge ai_generated">' + esc(positionLabel(insertion.position, insertion.positionLabel)) + "</span>" +
                '<span class="badge neutral">' + esc(styleLabel(style, insertion.styleLabel)) + "</span>" +
                '<span class="slot-time">' + esc(mediaKind) + " · " + esc(formatSeconds(insertion.durationSec)) + "</span>" +
                (text(insertion.slotId) ? '<span class="slot-time">槽位：' + esc(text(insertion.slotId)) + "</span>" : "") +
                "</div>" +
                '<div class="slot-title">' + esc(text(insertion.title) || "AI 元素植入") + "</div>" +
                (text(insertion.reason) ? '<div class="slot-desc">' + esc(text(insertion.reason)) + "</div>" : "") +
                (text(insertion.prompt) ? '<pre class="prompt-box">' + esc(text(insertion.prompt)) + "</pre>" : "") +
                "</article>"
            );
        });
        return '<div class="ai-list">' + cards.join("") + "</div>";
    }

    function buildPlanMarkdown(version) {
        var lines = [];
        lines.push("# " + (text(version.name) || "未命名方案"));
        if (text(version.angle)) lines.push("切入角度：" + text(version.angle));
        if (text(version.summary)) lines.push("方案摘要：" + text(version.summary));
        lines.push("预计总时长：" + formatSeconds(version.durationSec), "");
        lines.push("## 脚本一：达人口播文案脚本", text(version.oralScript) || "—", "");
        lines.push("## 脚本二：达人拍摄视频执行脚本", "", "### 分镜安排");
        (Array.isArray(version.shots) ? version.shots : []).forEach(function (shot, index) {
            lines.push(
                "【" + (text(shot.shotNo) || "镜头 " + (index + 1)) + "】" + (text(shot.timeRange) || formatSeconds(shot.durationSec)),
                "景别运镜：" + (text(shot.camera) || "—"),
                "画面动作：" + (text(shot.action) || "—"),
                "口播文案：" + (text(shot.spokenText) || "—"),
                "花字：" + (text(shot.overlayHint) || "—"),
                ""
            );
        });
        lines.push("### 槽位规划");
        (Array.isArray(version.videoSlots) ? version.videoSlots : []).forEach(function (slot, index) {
            lines.push(
                "#" + (index + 1) + " " + (text(slot.title) || "槽位") + " · " + formatTimeRange(slot.startSec, slot.durationSec) + " · " + slotLabel(slot.slotType),
                "画面说明：" + (text(slot.description) || "—")
            );
            if (text(slot.spokenText)) lines.push("口播：" + text(slot.spokenText));
            if (text(slot.overlayText)) lines.push("花字：" + text(slot.overlayText));
            if (text(slot.aiPrompt)) lines.push("AI 提示词：" + text(slot.aiPrompt));
            lines.push("");
        });
        lines.push("### AI 元素植入");
        (Array.isArray(version.aiInsertions) ? version.aiInsertions : []).forEach(function (insertion, index) {
            lines.push(
                "#" + (index + 1) + " " + (text(insertion.title) || "AI 植入") + " · " +
                positionLabel(insertion.position, insertion.positionLabel) + " · " +
                styleLabel(insertion.style, insertion.styleLabel),
                "理由：" + (text(insertion.reason) || "—"),
                "提示词：" + (text(insertion.prompt) || "—"),
                ""
            );
        });
        return lines.join("\n").trim();
    }

    function renderPlanBody() {
        var data = state.data;
        var versions = data && data.scriptPlan && Array.isArray(data.scriptPlan.versions) ? data.scriptPlan.versions : [];
        var version = versions.find(function (item) { return text(item.id) === state.activeVersionId; }) || versions[0];
        if (!version) {
            bodyEl.innerHTML = '<div class="card"><p class="empty">该方案尚未生成脚本内容。</p></div>';
            return;
        }
        var slots = Array.isArray(version.videoSlots) ? version.videoSlots : [];
        var insertions = Array.isArray(version.aiInsertions) ? version.aiInsertions : [];
        var insertionsBySlot = {};
        insertions.forEach(function (insertion) {
            var slotId = text(insertion.slotId);
            if (!slotId) return;
            if (!insertionsBySlot[slotId]) insertionsBySlot[slotId] = [];
            insertionsBySlot[slotId].push(insertion);
        });
        var aiSlotCount = slots.filter(function (slot) { return text(slot.slotType) === "ai_generated"; }).length;
        var isRecommended = text(data.selectedVersionId) === text(version.id);
        var oralScript = text(version.oralScript);
        if (!oralScript) {
            oralScript = (Array.isArray(version.shots) ? version.shots : [])
                .map(function (shot) { return text(shot.spokenText); })
                .filter(Boolean)
                .join("\n");
        }
        var head =
            '<section class="card">' +
            '<div class="card-head">' +
            "<div>" +
            '<h2>' + esc(text(version.name) || "未命名方案") + (isRecommended ? ' <span class="badge ai_generated">推荐方案</span>' : "") + "</h2>" +
            '<p class="sub">' + (text(version.angle) ? "切角：" + esc(text(version.angle)) + " · " : "") + "预计总时长 " + esc(formatSeconds(version.durationSec)) + "</p>" +
            (text(version.summary) ? '<p class="sub">' + esc(text(version.summary)) + "</p>" : "") +
            "</div>" +
            '<div class="actions">' +
            '<button type="button" class="btn small" data-action="copy-oral">复制口播文案</button>' +
            '<button type="button" class="btn small" data-action="copy-plan">复制完整方案</button>' +
            "</div>" +
            "</div>" +
            '<div class="stats">' +
            '<span class="stat">' + (Array.isArray(version.shots) ? version.shots.length : 0) + " 个分镜</span>" +
            '<span class="stat">' + slots.length + " 个视频槽位</span>" +
            '<span class="stat">' + aiSlotCount + " 个 AI 槽位</span>" +
            '<span class="stat">' + insertions.length + " 处 AI 植入</span>" +
            "</div>" +
            "</section>";
        var oral =
            '<section class="card">' +
            '<div class="card-head"><div><h2>脚本一：达人口播文案脚本</h2>' +
            '<p class="sub">第一人称口播成稿，括号内为动作、画面与花字提示。</p></div>' +
            '<div class="actions"><button type="button" class="btn small" data-action="copy-oral">复制口播文案</button></div></div>' +
            '<pre class="oral-script">' + esc(oralScript || "暂无口播文案。") + "</pre>" +
            "</section>";
        var execution =
            '<section class="card">' +
            '<div class="card-head"><div><h2>脚本二：达人拍摄视频执行脚本</h2>' +
            '<p class="sub">分镜安排、视频槽位时间轴与 AI 元素植入位置。</p></div></div>' +
            '<h3>1. 分镜安排</h3>' + buildShotsTable(version) +
            '<h3>2. 槽位规划（时间轴）</h3>' + buildTimeline(version, insertionsBySlot) +
            '<h3>3. AI 元素植入</h3>' + buildAIInsertions(version) +
            "</section>";
        bodyEl.innerHTML = '<div class="plan-body">' + head + oral + execution + "</div>";
        bodyEl.querySelectorAll(".timeline-seg[data-grow]").forEach(function (segment) {
            var grow = number(segment.getAttribute("data-grow"), 1);
            segment.style.flexGrow = String(Math.max(1, grow));
        });
        bodyEl.querySelectorAll('[data-action="copy-oral"]').forEach(function (button) {
            button.addEventListener("click", function () { copyText(oralScript, button); });
        });
        bodyEl.querySelectorAll('[data-action="copy-plan"]').forEach(function (button) {
            button.addEventListener("click", function () { copyText(buildPlanMarkdown(version), button); });
        });
    }

    function renderPlanTabs() {
        var data = state.data;
        var versions = data && data.scriptPlan && Array.isArray(data.scriptPlan.versions) ? data.scriptPlan.versions : [];
        tabsEl.innerHTML = versions.map(function (version, index) {
            var active = text(version.id) === state.activeVersionId;
            var recommended = text(data.selectedVersionId) === text(version.id);
            return (
                '<button type="button" class="plan-tab" role="tab" aria-selected="' + (active ? "true" : "false") + '" data-version-id="' + esc(text(version.id)) + '">' +
                '<span class="plan-tab-name">' + esc((index + 1) + ". " + (text(version.name) || "未命名方案")) + (recommended ? " · 推荐" : "") + "</span>" +
                '<span class="plan-tab-sub">' + esc(formatSeconds(version.durationSec)) + " · " + (Array.isArray(version.shots) ? version.shots.length : 0) + " 镜 · " + (Array.isArray(version.videoSlots) ? version.videoSlots.length : 0) + " 槽位</span>" +
                "</button>"
            );
        }).join("");
        tabsEl.querySelectorAll("[data-version-id]").forEach(function (button) {
            button.addEventListener("click", function () {
                var versionId = button.getAttribute("data-version-id") || "";
                if (!versionId) return;
                state.activeVersionId = versionId;
                var url = new URL(window.location.href);
                url.searchParams.set("plan", versionId);
                window.history.replaceState(null, "", url.pathname + url.search + url.hash);
                renderPlanTabs();
                renderPlanBody();
            });
        });
    }

    function renderAll() {
        var data = state.data;
        titleEl.textContent = text(data.title) || "达人拍摄方案";
        var versions = data.scriptPlan && Array.isArray(data.scriptPlan.versions) ? data.scriptPlan.versions : [];
        var updated = text(data.updatedAt);
        metaEl.textContent = versions.length > 0
            ? "共 " + versions.length + " 套可选方案" + (updated ? " · 更新于 " + updated.slice(0, 10) : "")
            : (updated ? "更新于 " + updated.slice(0, 10) : "");
        renderProduct(data);
        if (!data.scriptPlan || versions.length === 0) {
            plansEl.hidden = true;
            showStatus("该分享方案尚未生成脚本内容。", false);
            return;
        }
        hideStatus();
        plansEl.hidden = false;
        renderPlanTabs();
        renderPlanBody();
        printEl.hidden = false;
    }

    function load() {
        var segments = window.location.pathname.split("/").filter(Boolean);
        var token = segments.length > 0 ? segments[segments.length - 1] : "";
        if (!token) {
            showStatus("分享链接无效或缺少分享令牌。", true);
            titleEl.textContent = "分享链接无效";
            return;
        }
        fetch("/api/commerce/share/" + encodeURIComponent(token), { credentials: "omit", headers: { Accept: "application/json" } })
            .then(function (response) {
                return response.json().catch(function () { return null; }).then(function (payload) {
                    return { ok: response.ok, status: response.status, payload: payload };
                });
            })
            .then(function (result) {
                var payload = result.payload;
                if (!result.ok || !payload || payload.code !== 0 || !payload.data) {
                    var message = payload && payload.msg ? payload.msg : "分享链接不存在或已失效";
                    showStatus(message, true);
                    titleEl.textContent = "无法查看该分享方案";
                    return;
                }
                state.data = payload.data;
                var versions = state.data.scriptPlan && Array.isArray(state.data.scriptPlan.versions) ? state.data.scriptPlan.versions : [];
                var requested = text(new URLSearchParams(window.location.search).get("plan"));
                var preferred = requested && versions.some(function (item) { return text(item.id) === requested; })
                    ? requested
                    : (versions.some(function (item) { return text(item.id) === text(state.data.selectedVersionId); })
                        ? text(state.data.selectedVersionId)
                        : (versions[0] ? text(versions[0].id) : ""));
                state.activeVersionId = preferred;
                renderAll();
            })
            .catch(function () {
                showStatus("网络异常，无法加载分享方案，请稍后重试。", true);
                titleEl.textContent = "无法查看该分享方案";
            });
    }

    printEl.addEventListener("click", function () { window.print(); });
    load();
})();

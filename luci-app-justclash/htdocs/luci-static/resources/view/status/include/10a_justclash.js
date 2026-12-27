"use strict";
"require baseclass";
"require rpc";
"require ui";

const callJustClashStatus = rpc.declare({
    object: "justclash",
    method: "status",
    params: []
});

const callJustClashVersions = rpc.declare({
    object: "justclash",
    method: "versions",
    params: []
});

const callJustClashStart = rpc.declare({
    object: "justclash",
    method: "start",
    params: [],
    timeout: 120000
});

const callJustClashStop = rpc.declare({
    object: "justclash",
    method: "stop",
    params: [],
    timeout: 60000
});

const callJustClashRestart = rpc.declare({
    object: "justclash",
    method: "restart",
    params: [],
    timeout: 120000
});

const callJustClashBypass = rpc.declare({
    object: "justclash",
    method: "bypass",
    params: ["enabled"],
    timeout: 30000
});

const callJustClashCoreRestart = rpc.declare({
    object: "justclash",
    method: "core_restart",
    params: [],
    timeout: 30000
});

const callSessionAccess = rpc.declare({
    object: "session",
    method: "access",
    params: ["scope", "object", "function"],
    expect: { access: false }
});

let permissionsPromise = null;
let versionsPromise = null;
let currentTable = null;
let lastStatus = null;
let lastPerms = null;
let lastVersions = null;
let pendingAction = null;
let bypassOverride = null;
let runningOverride = null;

const getActionPermissions = () => {
    if (!permissionsPromise) {
        permissionsPromise = Promise.all([
            L.resolveDefault(callSessionAccess("ubus", "justclash", "start"), false),
            L.resolveDefault(callSessionAccess("ubus", "justclash", "stop"), false),
            L.resolveDefault(callSessionAccess("ubus", "justclash", "restart"), false),
            L.resolveDefault(callSessionAccess("ubus", "justclash", "bypass"), false),
            L.resolveDefault(callSessionAccess("ubus", "justclash", "core_restart"), false)
        ]).then((res) => ({
            start: !!res[0],
            stop: !!res[1],
            restart: !!res[2],
            bypass: !!res[3],
            coreRestart: !!res[4]
        }));
    }
    return permissionsPromise;
};

const getEffectiveRunState = (status) => {
    const serverRunning = !!(status && status.running);
    const serverState = (status && status.state) || (serverRunning ? "running" : "stopped");
    if (runningOverride) {
        if (serverRunning === runningOverride.value || Date.now() >= runningOverride.until) {
            runningOverride = null;
        } else {
            return {
                isRunning: runningOverride.value,
                state: runningOverride.value ? "starting" : "stopped"
            };
        }
    }
    return {
        isRunning: serverRunning,
        state: serverState
    };
};

const getVersions = () => {
    if (!versionsPromise) {
        versionsPromise = L.resolveDefault(callJustClashVersions(), null).then((res) => {
            if (!res || res.code !== 0)
                return null;
            return {
                pkg: String(res.package_version || "").trim(),
                core: String(res.core_version || "").trim()
            };
        });
    }
    return versionsPromise;
};

const formatVersions = (versions) => {
    if (!versions)
        return "";
    const parts = [];
    if (versions.pkg)
        parts.push(versions.pkg);
    if (versions.core)
        parts.push(`${_("Core")} ${versions.core}`);
    return parts.join(" · ");
};

const formatRss = (kb) => {
    const val = Number(kb) || 0;
    if (val <= 0)
        return "—";
    return String.format("%1024.1mB", val * 1024);
};

const formatUptime = (seconds) => {
    const total = Math.max(0, Math.floor(Number(seconds) || 0));
    return String.format("%t", total);
};

const formatReloadTime = (value) => {
    const raw = String(value || "").trim();
    if (!raw)
        return "";
    const parsed = Date.parse(raw);
    if (isNaN(parsed))
        return raw;
    return new Date(parsed).toLocaleString();
};

const coloredText = (text, color) => E("span", {
    style: `color:${color}; font-weight:600;`
}, text);

const stateBadge = (text, color) => E("span", {
    style: `display:inline-flex; align-items:center; gap:0.35em; padding:0.1rem 0.5rem; border-radius:0.25rem; font-weight:600; line-height:1.25; color:${color}; border:1px solid color-mix(in srgb, ${color} 28%, transparent); background:color-mix(in srgb, ${color} 10%, transparent); white-space:nowrap;`
}, [
    E("span", { style: "display:inline-block; width:6px; height:6px; border-radius:50%; background:currentColor; flex-shrink:0;" }),
    text
]);

const row = (label, value) => E("tr", { class: "tr" }, [
    E("td", { class: "td left", width: "33%" }, label),
    E("td", { class: "td left" }, value)
]);

const buildQuickLinks = (isRunning) => {
    const items = [
        [_("Status"), ["admin", "services", "justclash", "status"]]
    ];
    if (isRunning) {
        items.push(
            [_("Nodes"), ["admin", "services", "justclash", "monitor", "nodes"]],
            [_("Connections"), ["admin", "services", "justclash", "monitor", "connections"]]
        );
    }
    items.push([_("Logs"), ["admin", "services", "justclash", "logs", "service_logs"]]);

    const nodes = [];
    for (let i = 0; i < items.length; i++) {
        if (i > 0)
            nodes.push(document.createTextNode("·"));
        nodes.push(E("a", { href: L.url.apply(L, items[i][1]) }, items[i][0]));
    }
    return E("div", {
        class: "cbi-section-actions",
        style: "display:inline-flex; flex-wrap:wrap; align-items:center; gap:0.35em; flex:0 1 auto; width:auto; padding-top:0; margin-top:0;"
    }, nodes);
};

const notifyResult = (result, fallbackError) => {
    if (result && result.code === 0) {
        ui.addTimeLimitedNotification(null, E("p", {}, result.stdout || _("Done.")), 4000, "info");
        return true;
    }
    const msg = result && result.stdout ? result.stdout : fallbackError;
    ui.addNotification(null, E("p", {}, msg), "danger");
    return false;
};

const rerender = () => {
    if (!currentTable || !currentTable.parentNode || !document.body.contains(currentTable))
        return;
    const nextTable = buildTable(lastStatus, lastPerms, lastVersions);
    currentTable.parentNode.replaceChild(nextTable, currentTable);
    currentTable = nextTable;
};

const getEffectiveBypassed = (status) => {
    const serverBypassed = !!(status && status.bypassed);
    if (bypassOverride) {
        if (serverBypassed === bypassOverride.value || Date.now() >= bypassOverride.until) {
            bypassOverride = null;
        } else {
            return bypassOverride.value;
        }
    }
    return serverBypassed;
};

const runAction = async (action, targetValue, fallbackError) => {
    if (pendingAction)
        return;

    pendingAction = action;
    rerender();

    try {
        let res = null;
        if (action === "start")
            res = await callJustClashStart();
        else if (action === "stop")
            res = await callJustClashStop();
        else if (action === "restart")
            res = await callJustClashRestart();
        else if (action === "bypass")
            res = await callJustClashBypass(targetValue);
        else
            res = await callJustClashCoreRestart();

        if (notifyResult(res, fallbackError)) {
            if (action === "start" || action === "restart") {
                runningOverride = { value: true, until: Date.now() + 10000 };
                bypassOverride = null;
                if (lastStatus)
                    lastStatus = Object.assign({}, lastStatus, { running: true, state: "starting", bypassed: false });
            } else if (action === "stop") {
                runningOverride = { value: false, until: Date.now() + 10000 };
                bypassOverride = null;
                if (lastStatus)
                    lastStatus = Object.assign({}, lastStatus, { running: false, state: "stopped", bypassed: false });
            } else if (action === "bypass") {
                bypassOverride = { value: targetValue, until: Date.now() + 8000 };
                if (lastStatus)
                    lastStatus = Object.assign({}, lastStatus, { bypassed: targetValue });
            }
            const freshStatus = await L.resolveDefault(callJustClashStatus(), null);
            if (freshStatus && freshStatus.code === 0)
                lastStatus = freshStatus;
        }
    } catch (err) {
        ui.addNotification(null, E("p", {}, (err && err.message) || fallbackError), "danger");
    } finally {
        pendingAction = null;
        rerender();
    }
};

const buildActionButtons = (isRunning, state, bypassed, perms) => {
    const buttons = [];
    const transitioning = state === "starting" || state === "stopping";
    const actionsEnabled = isRunning && state === "running" && !pendingAction;

    const showToggle = perms && (isRunning ? perms.stop : perms.start);
    if (showToggle) {
        const action = isRunning ? "stop" : "start";
        let label = isRunning ? _("Stop") : _("Start");
        if (pendingAction === "start")
            label = `${_("Starting")}...`;
        else if (pendingAction === "stop")
            label = `${_("Stopping")}...`;
        const attrs = {
            type: "button",
            class: `cbi-button ${isRunning ? "cbi-button-negative" : "cbi-button-positive"}`,
            click: () => runAction(
                action,
                !isRunning,
                isRunning ? _("Failed to stop the service.") : _("Failed to start the service.")
            )
        };
        if (pendingAction || transitioning)
            attrs.disabled = true;
        buttons.push(E("button", attrs, label));
    }

    if (perms && perms.restart) {
        const attrs = {
            type: "button",
            class: "cbi-button cbi-button-action",
            click: () => runAction("restart", false, _("Failed to restart the service."))
        };
        if (pendingAction || transitioning)
            attrs.disabled = true;
        const label = pendingAction === "restart" ? _("Restarting...") : _("Restart");
        buttons.push(E("button", attrs, label));
    }

    if (perms && perms.coreRestart) {
        const attrs = {
            type: "button",
            class: "cbi-button cbi-button-action",
            click: () => runAction("core_restart", false, _("Failed to restart Mihomo core."))
        };
        if (!actionsEnabled)
            attrs.disabled = true;
        const label = pendingAction === "core_restart" ? _("Restarting...") : _("Restart core");
        buttons.push(E("button", attrs, label));
    }

    if (perms && perms.bypass) {
        const nextBypass = !bypassed;
        let label = bypassed ? _("Disable bypass") : _("Enable bypass");
        if (pendingAction === "bypass")
            label = nextBypass ? _("Enabling bypass...") : _("Disabling bypass...");
        const attrs = {
            type: "button",
            class: `cbi-button ${bypassed ? "cbi-button-positive" : "cbi-button-neutral"}`,
            click: () => runAction("bypass", nextBypass, _("Failed to toggle bypass mode."))
        };
        if (!actionsEnabled)
            attrs.disabled = true;
        buttons.push(E("button", attrs, label));
    }

    if (buttons.length === 0)
        return null;

    return E("div", {
        class: "cbi-section-actions",
        style: "display:inline-flex; flex-wrap:wrap; gap:0.4em; flex:0 1 auto; width:auto; padding-top:0; margin-top:0;"
    }, buttons);
};

const buildTable = (status, perms, versions) => {
    const versionsText = formatVersions(versions);

    if (!status || status.code !== 0) {
        const naRows = [row(_("State"), E("em", {}, "N/A"))];
        if (versionsText)
            naRows.push(row(_("Version"), versionsText));
        const naLinks = buildQuickLinks(false);
        naLinks.style.marginLeft = "auto";
        naRows.push(E("tr", { class: "tr" }, [
            E("td", { class: "td left", colspan: 2 }, E("div", {
                style: "display:flex; flex-wrap:wrap; align-items:center; justify-content:space-between; gap:0.5em;"
            }, [naLinks]))
        ]));
        return E("table", { class: "table" }, naRows);
    }

    const runState = getEffectiveRunState(status);
    const isRunning = runState.isRunning;
    const state = runState.state;
    const bypassed = isRunning ? getEffectiveBypassed(status) : false;
    const stateNodes = [];

    if (state === "starting") {
        stateNodes.push(stateBadge(_("Starting"), "var(--warn-color-high, #f08c00)"));
    } else if (state === "stopping") {
        stateNodes.push(stateBadge(_("Stopping"), "var(--warn-color-high, #f08c00)"));
    } else if (isRunning && state === "running") {
        stateNodes.push(stateBadge(_("Running"), "var(--success-color-high, #2f9e44)"));
        if (bypassed) {
            stateNodes.push(
                document.createTextNode(" · "),
                coloredText(_("Bypass enabled"), "var(--warn-color-high, #f08c00)")
            );
        }
    } else {
        stateNodes.push(stateBadge(_("Stopped"), "var(--error-color-high, #f44336)"));
    }

    const rows = [
        row(_("State"), stateNodes)
    ];

    const uptime = Number(status.uptime_seconds) || 0;
    const coreUptime = Number(status.core_uptime_seconds) || 0;
    if (isRunning && uptime > 0) {
        let uptimeText = formatUptime(uptime);
        if (coreUptime > 0 && Math.abs(uptime - coreUptime) >= 5)
            uptimeText += ` · ${_("Core")} ${formatUptime(coreUptime)}`;
        rows.push(row(_("Uptime"), uptimeText));
    }

    const restarts = Number(status.restarts) || 0;
    if (restarts > 0) {
        rows.push(row(_("Restarts"), coloredText(String(restarts), "var(--warn-color-high, #f08c00)")));
    }

    if (versionsText) {
        rows.push(row(_("Version"), versionsText));
    }

    const orchRss = Number(status.orchestrator_rss_kb) || 0;
    const coreRss = Number(status.mihomo_rss_kb) || 0;
    if (isRunning && (orchRss > 0 || coreRss > 0)) {
        const totalRss = orchRss + coreRss;
        rows.push(row(
            _("Memory"),
            `${formatRss(totalRss)} (${_("Orch")} ${formatRss(orchRss)} · ${_("Core")} ${formatRss(coreRss)})`
        ));
    }

    const lastReloadAt = formatReloadTime(status.last_reload_at);
    if (lastReloadAt) {
        rows.push(row(_("Last reload"), lastReloadAt));
    }

    if (status.last_reload_error) {
        rows.push(row(
            _("Last reload failed: ").trim(),
            E("span", { style: "color:var(--error-color-high, #f44336);" }, status.last_reload_error)
        ));
    }

    const footerContent = [];
    const actionButtons = buildActionButtons(isRunning, state, bypassed, perms);
    if (actionButtons)
        footerContent.push(actionButtons);
    const quickLinks = buildQuickLinks(isRunning);
    quickLinks.style.marginLeft = "auto";
    footerContent.push(quickLinks);

    rows.push(E("tr", { class: "tr" }, [
        E("td", { class: "td left", colspan: 2 }, E("div", {
            style: "display:flex; flex-wrap:wrap; align-items:center; justify-content:space-between; gap:0.5em;"
        }, footerContent))
    ]));

    return E("table", { class: "table" }, rows);
};

return baseclass.extend({
    title: _("JustClash"),

    load() {
        return Promise.all([
            L.resolveDefault(callJustClashStatus(), null),
            getActionPermissions(),
            getVersions()
        ]);
    },

    render(data) {
        lastStatus = data ? data[0] : null;
        lastPerms = data ? data[1] : null;
        lastVersions = data ? data[2] : null;
        currentTable = buildTable(lastStatus, lastPerms, lastVersions);
        return currentTable;
    }
});

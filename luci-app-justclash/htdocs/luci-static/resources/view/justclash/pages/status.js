"use strict";
"require ui";
"require view";
"require uci";
"require view.justclash.api.ubus as ubusApi";
"require view.justclash.common as common";
"require view.justclash.api.mihomo as mihomoApi";
"require view.justclash.lib.status_actions as statusActions";
"require view.justclash.lib.status_runtime as statusRuntime";
"require view.justclash.lib.status_charts as statusCharts";

const actions = statusActions.create({
    notificationTimeout: common.notificationTimeout
});

const buttonsIDs = {
    START: "button-start",
    RESTART: "button-restart",
    BYPASS: "button-bypass",
    ENABLE: "button-enable",
    UPDATE: "button-update",
    FLUSH_CACHE: "button-flush-cache",
    DIAGNOSTICS: "button-diagnostics",
    MIHOMO_CONFIG: "button-mihomo-config",
    SERVICE_CONFIG: "button-service-config"
};

const buttons = {
    POSITIVE: "cbi-button-positive",
    NEGATIVE: "cbi-button-negative",
    NEUTRAL: "cbi-button-neutral",
    ACTION: "cbi-button-action"
};

const boolToWordAutostart = (val) => val ? _("Enabled") : _("Disabled");
const boolToWordYesNo = (val) => val ? _("Yes") : _("No");

const formatServiceState = (isRunning, state) => {
    if (!isRunning)
        return { label: _("Stopped"), className: "jc-status-text-inactive" };
    if (state === "starting")
        return { label: _("Starting"), className: "jc-status-text-warn" };
    if (state === "stopping")
        return { label: _("Stopping"), className: "jc-status-text-warn" };
    return { label: _("Running"), className: "jc-status-text-active" };
};

const formatSpeed = (bytesPerSec) => common.formatBytes(bytesPerSec) + "/s";
const formatClock = (unixSec) => new Date(unixSec * 1000).toTimeString().slice(0, 8);
const formatUptime = (seconds) => {
    if (!Number.isSafeInteger(seconds) || seconds < 0)
        return "—";
    const d = Math.floor(seconds / 86400);
    const h = Math.floor((seconds % 86400) / 3600);
    const m = Math.floor((seconds % 3600) / 60);
    const s = seconds % 60;
    if (d > 0)
        return `${d}d ${h}h`;
    if (h > 0)
        return `${h}h ${m}m`;
    if (m > 0)
        return `${m}m`;
    return `${s}s`;
};

const formatLastReload = (iso) => {
    if (!iso || typeof iso !== "string")
        return { text: "—", title: "" };
    const date = new Date(iso);
    if (Number.isNaN(date.getTime()))
        return { text: "—", title: "" };
    return { text: date.toTimeString().slice(0, 8), title: date.toLocaleString() };
};

const formatPrettyJson = (raw) => {
    if (typeof raw !== "string" || !raw.trim())
        return raw || "";
    try {
        return JSON.stringify(JSON.parse(raw), null, 2);
    } catch {
        return raw;
    }
};

const setChildren = (node, children) => {
    while (node.firstChild)
        node.removeChild(node.firstChild);
    for (const child of children)
        node.appendChild(typeof child === "string" ? document.createTextNode(child) : child);
};

const createActionButton = (action, cssClass, label, handler) =>
    E("button", {
        class: `cbi-button ${cssClass}`,
        id: action,
        click: handler,
        title: label,
        "aria-label": label
    }, [label]);

const createComboButton = (id, defaultValue, items, onSelect) => {
    const choices = {};
    const classes = {};
    const order = [];
    const handlers = {};
    const validators = {};

    for (const item of items) {
        choices[item.value] = item.label;
        classes[item.value] = `cbi-button ${item.cssClass}`;
        order.push(item.value);
        handlers[item.value] = item.handler;
        if (item.isEnabled)
            validators[item.value] = item.isEnabled;
    }

    let lastCtx = null;
    const isValueEnabled = (value) => {
        const check = validators[value];
        return !check || !lastCtx || !!check(lastCtx);
    };

    const combo = new ui.ComboButton(defaultValue, choices, {
        classes,
        sort: order,
        click: (_ev, value) => {
            if (!isValueEnabled(value))
                return;
            if (onSelect)
                onSelect(value);
            else if (handlers[value])
                handlers[value]();
        }
    });

    const node = combo.render();
    node.id = id;

    const sync = (ctx) => {
        if (ctx !== undefined)
            lastCtx = ctx;
        const selected = combo.getValue();
        let anyEnabled = false;

        for (const value of order) {
            const enabled = isValueEnabled(value);
            if (enabled)
                anyEnabled = true;
            const li = node.querySelector(`ul:not(.preview) > li[data-value="${value}"]`);
            if (li) {
                li.classList.toggle("jc-item-disabled", !enabled);
                if (enabled)
                    li.removeAttribute("aria-disabled");
                else
                    li.setAttribute("aria-disabled", "true");
            }
        }

        if (!anyEnabled) {
            node.setAttribute("disabled", "");
            node.classList.remove("jc-face-disabled");
        } else {
            node.removeAttribute("disabled");
            node.classList.toggle("jc-face-disabled", !isValueEnabled(selected));
        }
    };

    const origToggleItem = combo.toggleItem.bind(combo);
    combo.toggleItem = (sb, ...args) => {
        const rv = origToggleItem(sb, ...args);
        sync();
        return rv;
    };

    return { node, sync };
};

const createConfigComboButton = (id, safeLabel, unsafeLabel, onSafe, onUnsafe) =>
    createComboButton(id, "safe", [
        { value: "safe", label: safeLabel, cssClass: buttons.ACTION, handler: onSafe },
        { value: "unsafe", label: unsafeLabel, cssClass: buttons.NEGATIVE, handler: onUnsafe }
    ]).node;

const createSummaryRow = (label, valueNode) => E("div", { class: "jc-summary-row" }, [
    E("span", { class: "jc-summary-key" }, label),
    E("span", { class: "jc-summary-value" }, [valueNode])
]);

const createSummaryCard = (title, rows) => E("div", { class: "jc-card" }, [
    E("strong", { class: "jc-card-title" }, title),
    E("div", { class: "jc-summary-body" }, rows)
]);

const createTopGrid = (results, dynamicElements) => E("div", { class: "jc-top-grid" }, [
    createSummaryCard(_("Orchestrator"), [
        createSummaryRow(_("State"), dynamicElements.serviceBadge),
        createSummaryRow(_("Enabled on boot"), dynamicElements.autoBadge),
        createSummaryRow(_("Orchestrator version"), dynamicElements.packageValue),
        createSummaryRow(_("Bypass enabled"), dynamicElements.bypassBadge)
    ]),
    createSummaryCard(_("System"), [
        createSummaryRow(_("Router model"), results.infoDevice),
        createSummaryRow(_("OpenWrt version"), results.infoOpenWrt),
        createSummaryRow(_("App LuCI version"), common.justclashLuciVersion),
        createSummaryRow(_("Mihomo version"), dynamicElements.coreValue)
    ]),
    createSummaryCard(_("Runtime"), [
        createSummaryRow(_("Orchestrator"), dynamicElements.orchUptimeValue),
        createSummaryRow(_("Mihomo"), dynamicElements.coreUptimeValue),
        createSummaryRow(_("Core restarts"), dynamicElements.restartsValue),
        createSummaryRow(_("Last reload"), dynamicElements.lastReloadValue)
    ])
]);

const createKpiGrid = (dynamicElements) => E("div", { class: "jc-kpi-grid" }, [
    E("div", { class: "jc-card jc-kpi-card" }, [
        E("div", {}, [
            E("div", { class: "jc-kpi-head" }, [
                E("strong", { class: "jc-card-title jc-kpi-label" }, _("Speed")),
                E("span", { class: "jc-summary-value" }, [dynamicElements.speedNow])
            ]),
            E("div", { class: "jc-kpi-sub" }, [
                E("strong", { class: "jc-kpi-val" }, `${_("Total")}:`),
                dynamicElements.speedTotal
            ])
        ]),
        E("div", { class: "jc-kpi-plot is-empty", "data-plot": "speed", "data-empty-label": _("Stopped") }, [
            dynamicElements.speedPlotEl,
            dynamicElements.speedWindow,
            dynamicElements.speedPeak
        ])
    ]),
    E("div", { class: "jc-card jc-kpi-card" }, [
        E("div", {}, [
            E("div", { class: "jc-kpi-head" }, [
                E("strong", { class: "jc-card-title jc-kpi-label" }, _("Memory")),
                E("span", { class: "jc-summary-value" }, [dynamicElements.memNow])
            ]),
            E("div", { class: "jc-kpi-sub" }, [
                dynamicElements.memSplit
            ])
        ]),
        E("div", { class: "jc-kpi-plot is-empty", "data-plot": "memory", "data-empty-label": _("Stopped") }, [
            dynamicElements.memPlotEl,
            dynamicElements.memWindow,
            dynamicElements.memPeak
        ])
    ]),
    E("div", { class: "jc-card jc-kpi-card" }, [
        E("div", {}, [
            E("div", { class: "jc-kpi-head" }, [
                E("strong", { class: "jc-card-title jc-kpi-label" }, _("Connections")),
                E("span", { class: "jc-summary-value" }, [dynamicElements.connectionsValue])
            ]),
            E("div", { class: "jc-kpi-sub" }, [
                E("span", {}, _("Active sockets"))
            ])
        ]),
        E("div", { class: "jc-kpi-plot is-empty", "data-plot": "connections", "data-empty-label": _("Stopped") }, [
            dynamicElements.connPlotEl,
            dynamicElements.connWindow,
            dynamicElements.connPeak
        ])
    ]),
    E("div", { class: "jc-card jc-kpi-card" }, [
        E("div", {}, [
            E("div", { class: "jc-kpi-head" }, [
                E("strong", { class: "jc-card-title jc-kpi-label" }, _("Rules"))
            ]),
            E("div", { class: "jc-kpi-metrics" }, [
                E("div", { class: "jc-kpi-metric" }, [
                    E("span", { class: "jc-summary-key" }, _("Rules")),
                    E("span", { class: "jc-summary-value" }, [dynamicElements.rulesValue])
                ]),
                E("div", { class: "jc-kpi-metric" }, [
                    E("span", { class: "jc-summary-key" }, _("Rulesets")),
                    E("span", { class: "jc-summary-value" }, [dynamicElements.rulesetsValue])
                ])
            ])
        ])
    ])
]);

const updateStatusUI = (elements, nextStatus, ruleCount, rulesetCount, connectionCount) => {
    const isAutostarting = !!nextStatus.isAutostarting;
    const isRunning = !!nextStatus.isRunning;
    const state = nextStatus.state || (isRunning ? "running" : "stopped");
    const bypassed = !!nextStatus.bypassed;
    const reloadError = typeof nextStatus.lastReloadError === "string" ? nextStatus.lastReloadError : "";
    const runningChanged = elements.lastRunning !== isRunning;
    const stateChanged = elements.lastState !== state;
    const autostartChanged = elements.lastAutostarting !== isAutostarting;
    const bypassedChanged = elements.lastBypassed !== bypassed;

    elements.currentRunning = isRunning;
    elements.currentState = state;
    elements.currentAutostarting = isAutostarting;
    elements.currentBypassed = bypassed;

    if (elements.reloadAlert) {
        if (reloadError) {
            elements.reloadAlertText.textContent = reloadError;
            elements.reloadAlert.style.display = "";
        } else {
            elements.reloadAlert.style.display = "none";
        }
    }

    if (elements.orchUptimeValue) {
        const orchUp = nextStatus.uptimeSeconds;
        elements.orchUptimeValue.textContent = isRunning && (orchUp > 0 || state === "running") ? formatUptime(orchUp) : "—";
    }
    if (elements.coreUptimeValue) {
        const coreUp = nextStatus.coreUptimeSeconds;
        elements.coreUptimeValue.textContent = isRunning && (coreUp > 0 || state === "running") ? formatUptime(coreUp) : "—";
    }
    if (elements.restartsValue) {
        if (!isRunning) {
            elements.restartsValue.textContent = "—";
            elements.restartsValue.className = "jc-status-text";
        } else {
            const count = Number.isSafeInteger(nextStatus.restarts) && nextStatus.restarts >= 0 ? nextStatus.restarts : 0;
            elements.restartsValue.textContent = String(count);
            elements.restartsValue.className = count > 0 ? "jc-status-text jc-status-text-warn" : "jc-status-text";
        }
    }
    if (elements.lastReloadValue) {
        if (!isRunning) {
            elements.lastReloadValue.textContent = "—";
            elements.lastReloadValue.title = "";
        } else {
            const formatted = formatLastReload(nextStatus.lastReloadAt);
            elements.lastReloadValue.textContent = formatted.text;
            elements.lastReloadValue.title = formatted.title;
        }
    }

    if (elements.rulesValue)
        elements.rulesValue.textContent = ruleCount === null ? "—" : String(ruleCount);
    if (elements.rulesetsValue)
        elements.rulesetsValue.textContent = rulesetCount === null ? "—" : String(rulesetCount);
    if (elements.connectionsValue && (!elements.charts || !isRunning))
        elements.connectionsValue.textContent = connectionCount === null ? "—" : String(connectionCount);

    if ((runningChanged || stateChanged) && elements.serviceBadge) {
        const badge = formatServiceState(isRunning, state);
        elements.serviceBadge.textContent = badge.label;
        elements.serviceBadge.className = `jc-status-text ${badge.className}`;
    }

    if (autostartChanged && elements.autoBadge) {
        elements.autoBadge.textContent = boolToWordAutostart(isAutostarting);
        elements.autoBadge.className = `jc-status-text ${isAutostarting ? "jc-status-text-active" : "jc-status-text-inactive"}`;
    }

    if (bypassedChanged && elements.bypassBadge) {
        elements.bypassBadge.textContent = boolToWordYesNo(bypassed);
        elements.bypassBadge.className = `jc-status-text ${bypassed ? "jc-status-text-warn" : ""}`;
    }

    const actionCtx = { isRunning, state };
    if (elements.restartCombo)
        elements.restartCombo.sync(actionCtx);
    if (elements.updateCombo)
        elements.updateCombo.sync(actionCtx);
    if (elements.flushCombo)
        elements.flushCombo.sync(actionCtx);

    if (elements.btnBypass) {
        elements.btnBypass.disabled = !isRunning || state !== "running";
        if (bypassedChanged || runningChanged) {
            const label = bypassed ? _("Disable bypass") : _("Enable bypass");
            elements.btnBypass.textContent = label;
            elements.btnBypass.className = `cbi-button ${bypassed ? buttons.POSITIVE : buttons.NEUTRAL}`;
            elements.btnBypass.title = label;
            elements.btnBypass.setAttribute("aria-label", label);
        }
    }

    if (autostartChanged && elements.btnAutoToggle) {
        const label = isAutostarting ? _("Disable on boot") : _("Enable on boot");
        elements.btnAutoToggle.textContent = label;
        elements.btnAutoToggle.className = `cbi-button ${isAutostarting ? buttons.NEGATIVE : buttons.POSITIVE}`;
        elements.btnAutoToggle.title = label;
        elements.btnAutoToggle.setAttribute("aria-label", label);
    }

    if (runningChanged && elements.btnToggle) {
        const label = isRunning ? _("Stop") : _("Start");
        elements.btnToggle.textContent = label;
        elements.btnToggle.className = `cbi-button ${isRunning ? buttons.NEGATIVE : buttons.POSITIVE}`;
        elements.btnToggle.title = label;
        elements.btnToggle.setAttribute("aria-label", label);
    }

    elements.lastRunning = isRunning;
    elements.lastState = state;
    elements.lastAutostarting = isAutostarting;
    elements.lastBypassed = bypassed;
};

return view.extend({
    handleSave: null,
    handleSaveApply: null,
    handleReset: null,

    async load() {
        let apiToken = "";

        try {
            await uci.load(common.binName);
            apiToken = uci.get(common.binName, "proxy", "api_password") || "";
            mihomoApi.setTls(uci.get(common.binName, "proxy", "api_tls") === "1");
        } catch { /* ignore */ }

        const boardPromise = ubusApi.getSystemBoard()
            .then(data => [
                data.model ? data.model.replace(/\s*\(.*\)\s*$/, "") : _("Error"),
                data.release && data.release.version ? data.release.version : _("Error")
            ])
            .catch(() => [_("Error"), _("Error")]);

        const statusPromise = ubusApi.getStatus()
            .catch(() => ({
                running: false,
                enabled: false,
                state: "stopped",
                bypassed: false
            }));

        const versionsPromise = ubusApi.getVersions()
            .catch(() => ({
                package_version: _("Error"),
                core_version: null
            }));

        const [serviceStatus, serviceVersions] = await Promise.all([statusPromise, versionsPromise]);
        const parsedStatus = statusRuntime.normalizeStatus(serviceStatus);
        const ready = parsedStatus.isRunning && parsedStatus.state === "running" && !document.hidden;
        const initialCount = parsedStatus.isRunning ? null : 0;
        let infoMihomoVersion = serviceVersions.core_version;
        let infoRuleCount = initialCount;
        let infoRulesetCount = initialCount;
        let infoConnectionCount = initialCount;

        if (ready) {
            [infoMihomoVersion, infoRuleCount, infoRulesetCount, infoConnectionCount] = await Promise.all([
                infoMihomoVersion && infoMihomoVersion !== "N/A"
                    ? infoMihomoVersion : mihomoApi.fetchVersion(apiToken).catch(() => null),
                statusRuntime.fetchRuleCount(apiToken),
                statusRuntime.fetchRulesetCount(apiToken),
                statusRuntime.fetchConnectionCount(apiToken)
            ]);
        }

        const [infoDevice, infoOpenWrt] = await boardPromise;

        return {
            infoDevice,
            infoOpenWrt,
            infoPackage: serviceVersions.package_version,
            infoCore: infoMihomoVersion || serviceVersions.core_version || _("Error"),
            initialStatus: ready ? parsedStatus : null,
            infoRuleCount,
            infoRulesetCount,
            infoConnectionCount,
            infoIsRunning: parsedStatus.isRunning,
            infoIsAutostarting: parsedStatus.isAutostarting,
            infoState: parsedStatus.state,
            infoBypassed: parsedStatus.bypassed,
            infoLastReloadError: parsedStatus.lastReloadError,
            infoLastReloadAt: parsedStatus.lastReloadAt,
            infoRestarts: parsedStatus.restarts,
            infoOrchestratorRssKb: parsedStatus.orchestratorRssKb,
            infoMihomoRssKb: parsedStatus.mihomoRssKb,
            infoUptimeSeconds: parsedStatus.uptimeSeconds,
            infoCoreUptimeSeconds: parsedStatus.coreUptimeSeconds,
            apiToken
        };
    },

    async render(results) {
        let actionInProgress = false;
        let visibilityChangeHandler = null;
        let beforeUnloadHandler = null;
        let poller = null;
        let sockets = null;
        let charts = null;
        let lastUpTotal = 0;
        let lastDownTotal = 0;

        const dynamicElements = {
            currentRunning: !!results.infoIsRunning,
            currentState: results.infoState || (results.infoIsRunning ? "running" : "stopped"),
            currentAutostarting: !!results.infoIsAutostarting,
            currentBypassed: !!results.infoBypassed,
            lastRunning: null,
            lastState: null,
            lastAutostarting: null,
            lastBypassed: null,
            charts: null
        };

        const cleanup = () => {
            poller?.stop();
            sockets?.stop();
            charts?.destroy();

            if (visibilityChangeHandler) {
                document.removeEventListener("visibilitychange", visibilityChangeHandler);
                visibilityChangeHandler = null;
            }
            if (beforeUnloadHandler) {
                window.removeEventListener("beforeunload", beforeUnloadHandler);
                beforeUnloadHandler = null;
            }
        };

        const serviceBadge = E("span", { class: "jc-status-text" }, _("Loading..."));
        const autoBadge = E("span", { class: "jc-status-text" }, _("Loading..."));
        const bypassBadge = E("span", { class: "jc-status-text" }, _("Loading..."));
        const packageValue = E("span", {}, results.infoPackage);
        const coreValue = E("span", {}, results.infoCore);
        const orchUptimeValue = E("span", {}, "—");
        const coreUptimeValue = E("span", {}, "—");
        const restartsValue = E("span", { class: "jc-status-text" }, "—");
        const lastReloadValue = E("span", {}, "—");

        const reloadAlertText = E("span", {}, "");
        const reloadAlert = E("div", { class: "alert-message warning jc-alert", style: "display:none;" }, [
            E("strong", {}, _("Last reload failed: ")),
            reloadAlertText
        ]);

        const speedNow = E("span", { class: "jc-traffic-inline" }, [
            E("span", { class: "jc-traffic-up" }, "↑ 0 B/s"),
            E("span", { class: "jc-traffic-sep" }, "·"),
            E("span", { class: "jc-traffic-down" }, "↓ 0 B/s")
        ]);
        const speedTotal = E("span", { class: "jc-traffic-inline" }, [
            E("span", { class: "jc-traffic-up" }, "↑ 0 B"),
            E("span", { class: "jc-traffic-sep" }, "·"),
            E("span", { class: "jc-traffic-down" }, "↓ 0 B")
        ]);
        const speedWindow = E("small", { class: "jc-kpi-time" }, "");
        const speedPeak = E("small", { class: "jc-kpi-peak" }, "");
        const speedPlotEl = E("div", { class: "jc-kpi-canvas" });

        const memNow = E("span", {}, "0 B");
        const memSplit = E("span", {}, _("Core — · Orch —"));
        const memWindow = E("small", { class: "jc-kpi-time" }, "");
        const memPeak = E("small", { class: "jc-kpi-peak" }, "");
        const memPlotEl = E("div", { class: "jc-kpi-canvas" });

        const connectionsValue = E("span", {}, results.infoIsRunning ? "—" : "0");
        const connWindow = E("small", { class: "jc-kpi-time" }, "");
        const connPeak = E("small", { class: "jc-kpi-peak" }, "");
        const connPlotEl = E("div", { class: "jc-kpi-canvas" });

        const rulesValue = E("span", {}, results.infoIsRunning ? "—" : "0");
        const rulesetsValue = E("span", {}, results.infoIsRunning ? "—" : "0");

        const renderSpeedTotal = () => {
            setChildren(speedTotal, [
                E("span", { class: "jc-traffic-up" }, `↑ ${common.formatBytes(lastUpTotal)}`),
                E("span", { class: "jc-traffic-sep" }, "·"),
                E("span", { class: "jc-traffic-down" }, `↓ ${common.formatBytes(lastDownTotal)}`)
            ]);
        };

        const renderSpeedCard = (snap) => {
            if (snap.empty) {
                setChildren(speedNow, [
                    E("span", { class: "jc-traffic-up" }, "↑ 0 B/s"),
                    E("span", { class: "jc-traffic-sep" }, "·"),
                    E("span", { class: "jc-traffic-down" }, "↓ 0 B/s")
                ]);
                speedWindow.textContent = "";
                speedPeak.textContent = "";
                renderSpeedTotal();
                return;
            }
            setChildren(speedNow, [
                E("span", { class: "jc-traffic-up" }, `↑ ${formatSpeed(snap.up)}`),
                E("span", { class: "jc-traffic-sep" }, "·"),
                E("span", { class: "jc-traffic-down" }, `↓ ${formatSpeed(snap.down)}`)
            ]);
            speedWindow.textContent = snap.hovering ? formatClock(snap.ts) : "";
            speedPeak.textContent = snap.peak > 0 ? `${_("peak")} ${formatSpeed(snap.peak)}` : "";
            renderSpeedTotal();
        };

        const renderMemCard = (snap) => {
            if (snap.empty) {
                memNow.textContent = "0 B";
                memSplit.textContent = _("Core — · Orch —");
                memWindow.textContent = "";
                memPeak.textContent = "";
                return;
            }
            memNow.textContent = common.formatBytes(snap.total);
            setChildren(memSplit, [
                E("span", { class: "jc-dot jc-dot-core" }),
                `${_("Core")} `,
                E("span", { class: "jc-kpi-val" }, common.formatBytes(snap.core)),
                " · ",
                E("span", { class: "jc-dot jc-dot-orch" }),
                `${_("Orch")} `,
                E("span", { class: "jc-kpi-val" }, common.formatBytes(snap.orch))
            ]);
            memWindow.textContent = snap.hovering ? formatClock(snap.ts) : "";
            memPeak.textContent = snap.peak > 0 ? `${_("max")} ${common.formatBytes(snap.peak)}` : "";
        };

        const renderConnCard = (snap) => {
            if (snap.empty) {
                connWindow.textContent = "";
                connPeak.textContent = "";
                return;
            }
            connectionsValue.textContent = String(snap.count);
            connWindow.textContent = snap.hovering ? formatClock(snap.ts) : "";
            connPeak.textContent = snap.peak > 0 ? `${_("max")} ${snap.peak}` : "";
        };

        const setPlotsEmpty = (empty) => {
            statusContainer.querySelectorAll(".jc-kpi-plot").forEach((el) => {
                el.classList.toggle("is-empty", empty);
            });
        };

        const pushStatusMetrics = (status, connectionCount) => {
            if (!status.isRunning) {
                lastUpTotal = 0;
                lastDownTotal = 0;
                setPlotsEmpty(true);
                charts?.reset();
                return;
            }
            setPlotsEmpty(false);
            charts?.ensureSeeded();
            charts?.pushMemory(status.mihomoRssKb * 1024, status.orchestratorRssKb * 1024);
            if (Number.isSafeInteger(connectionCount) && connectionCount >= 0)
                charts?.pushConnections(connectionCount);
        };

        const actionHandler = (task, forceRulesRefresh = false) => async () => {
            if (actionInProgress) return;
            actionInProgress = true;
            ui.showModal(_("Running command..."), [E("p", _("Please wait."))]);
            try {
                await task();
                await poller.refresh({ forceRulesRefresh });
            } catch (e) {
                ui.addTimeLimitedNotification(_("Error"), E("p", e.message), common.notificationTimeout, "danger");
                console.error(e);
            } finally {
                ui.hideModal();
                actionInProgress = false;
            }
        };

        const toggleHandler = async () => {
            const running = !!dynamicElements.currentRunning;
            const task = running ? () => ubusApi.stop() : () => ubusApi.start();
            return actionHandler(task, !running)();
        };

        const bypassToggleHandler = async () => {
            const nextBypass = !dynamicElements.currentBypassed;
            return actionHandler(() => ubusApi.setBypass(nextBypass))();
        };

        const autoToggleHandler = async () => {
            const enabled = !!dynamicElements.currentAutostarting;
            const task = enabled ? () => ubusApi.disable() : () => ubusApi.enable();
            return actionHandler(task)();
        };

        const btnToggle = createActionButton(buttonsIDs.START, buttons.POSITIVE, _("Start"), toggleHandler);
        const restartCombo = createComboButton(buttonsIDs.RESTART, "restart", [
            { value: "restart", label: _("Restart"), cssClass: buttons.ACTION, handler: actionHandler(() => ubusApi.restart(), true) },
            {
                value: "core",
                label: _("Restart core"),
                cssClass: buttons.ACTION,
                isEnabled: (ctx) => ctx.isRunning && ctx.state === "running",
                handler: actionHandler(() => ubusApi.coreRestart(), true)
            }
        ]);
        const btnBypass = createActionButton(buttonsIDs.BYPASS, buttons.NEUTRAL, _("Enable bypass"), bypassToggleHandler);
        const btnAutoToggle = createActionButton(buttonsIDs.ENABLE, buttons.POSITIVE, _("Enable on boot"), autoToggleHandler);

        const updateCombo = createComboButton(buttonsIDs.UPDATE, "data", [
            {
                value: "data",
                label: _("Update built-in data"),
                cssClass: buttons.ACTION,
                handler: actions.showConfirmRpc(
                    _("Update built-in data"),
                    _("This action downloads and replaces built-in service data files. If the download fails or the remote source returns bad data, service behavior may change until the next successful update."),
                    () => ubusApi.updateData()
                )
            },
            {
                value: "core",
                label: _("Update core"),
                cssClass: buttons.ACTION,
                handler: actions.showConfirmRpc(
                    _("Update Mihomo core"),
                    _("The core archive is downloaded and checked with SHA-256 and gzip before replacing the installed core. Download or verification failures keep the current core. There is no rollback after removal. The running service keeps using the previous core until you restart JustClash. Reload Status after restarting to see the new version."),
                    () => ubusApi.updateCore()
                )
            },
            {
                value: "rulesets",
                label: _("Update active rulesets"),
                cssClass: buttons.ACTION,
                isEnabled: (ctx) => ctx.isRunning,
                handler: actions.showUpdateRulesets(results.apiToken)
            }
        ]);
        const flushCombo = createComboButton(buttonsIDs.FLUSH_CACHE, "fakeip", [
            {
                value: "fakeip",
                label: _("Clear Fake-IP cache"),
                cssClass: buttons.NEGATIVE,
                isEnabled: (ctx) => ctx.isRunning,
                handler: actions.showFlushFakeIPCache(results.apiToken)
            },
            {
                value: "dns",
                label: _("Clear DNS cache"),
                cssClass: buttons.NEGATIVE,
                isEnabled: (ctx) => ctx.isRunning,
                handler: actions.showFlushDNSCache(results.apiToken)
            }
        ]);
        const diagUnsafeWarning = _("This report includes HWID, nftables set elements, and terse rule expressions. Do not share it publicly.");
        const diagnosticsCombo = createComboButton(buttonsIDs.DIAGNOSTICS, "safe", [
            {
                value: "safe",
                label: _("Run diagnostics"),
                cssClass: buttons.POSITIVE,
                handler: actions.showRpc(_("Diagnostic report"), false, () => ubusApi.diag())
            },
            {
                value: "unsafe",
                label: _("Run diagnostics unsafe"),
                cssClass: buttons.NEGATIVE,
                handler: actions.showRpc(_("Diagnostic report unsafe"), diagUnsafeWarning, () => ubusApi.diagUnsafe())
            }
        ]);

        Object.assign(dynamicElements, {
            serviceBadge,
            autoBadge,
            bypassBadge,
            packageValue,
            coreValue,
            orchUptimeValue,
            coreUptimeValue,
            restartsValue,
            lastReloadValue,
            reloadAlert,
            reloadAlertText,
            speedNow,
            speedTotal,
            speedWindow,
            speedPeak,
            speedPlotEl,
            memNow,
            memSplit,
            memWindow,
            memPeak,
            memPlotEl,
            connectionsValue,
            connWindow,
            connPeak,
            connPlotEl,
            rulesValue,
            rulesetsValue,
            btnToggle,
            restartCombo,
            btnBypass,
            btnAutoToggle,
            updateCombo,
            flushCombo
        });

        const topGrid = createTopGrid(results, dynamicElements);
        const kpiGrid = createKpiGrid(dynamicElements);

        const statusContainer = E("div", { class: "cbi-section fade-in" }, [
            reloadAlert,
            topGrid,
            kpiGrid
        ]);

        charts = statusCharts.createDashboardCharts({
            speedEl: speedPlotEl,
            memEl: memPlotEl,
            connEl: connPlotEl,
            onSpeedUpdate: renderSpeedCard,
            onMemUpdate: renderMemCard,
            onConnUpdate: renderConnCard,
            isMounted: () => document.body.contains(statusContainer)
        });
        dynamicElements.charts = charts;

        poller = statusRuntime.createPoller({
            token: results.apiToken,
            initialStatus: results.initialStatus,
            initialRuleCount: results.infoRuleCount,
            initialRulesetCount: results.infoRulesetCount,
            isMounted: () => document.body.contains(statusContainer),
            onUpdate: (update) => {
                const wasReady = !!dynamicElements.currentRunning && dynamicElements.currentState === "running";
                const isReady = !!update.isRunning && update.state === "running";
                updateStatusUI(dynamicElements, update, update.ruleCount, update.rulesetCount, update.connectionCount);
                pushStatusMetrics(update, update.connectionCount);

                if (isReady && !wasReady)
                    sockets?.connect();
                else if (!isReady && wasReady)
                    sockets?.stop();
            },
            onInactive: cleanup
        });

        sockets = statusRuntime.createSockets({
            token: results.apiToken,
            target: statusContainer,
            containerCheck: () => document.body.contains(statusContainer),
            onInactive: cleanup,
            onTraffic: (data) => {
                lastUpTotal = data.upTotal || 0;
                lastDownTotal = data.downTotal || 0;
                charts?.pushTraffic(data.up || 0, data.down || 0);
            }
        });

        const serviceActionSection = E("div", { class: "cbi-section fade-in" }, [
            E("h3", { class: "cbi-section-title" }, _("Service actions")),
            E("div", { class: "cbi-section-actions jc-primary-actions" }, [
                btnToggle,
                restartCombo.node,
                btnBypass,
                btnAutoToggle
            ])
        ]);

        const maintenanceActionSection = E("div", { class: "cbi-section fade-in" }, [
            E("h3", { class: "cbi-section-title" }, _("Maintenance")),
            E("div", { class: "cbi-section-actions jc-primary-actions" }, [
                updateCombo.node,
                flushCombo.node,
                diagnosticsCombo.node
            ])
        ]);

        const unsafeConfigWarning = _("This view contains unredacted secrets, passwords, and proxy links. Do not share screenshots of this window.");

        const configActionSection = E("div", { class: "cbi-section fade-in" }, [
            E("h3", { class: "cbi-section-title" }, _("Configuration")),
            E("div", { class: "cbi-section-actions jc-primary-actions" }, [
                createConfigComboButton(
                    buttonsIDs.MIHOMO_CONFIG,
                    _("Show Mihomo config"),
                    _("Show Mihomo config unsafe"),
                    actions.showRpc(_("Mihomo config"), false, () => ubusApi.getMihomoConfigRedacted()),
                    actions.showRpc(_("Mihomo config unsafe"), unsafeConfigWarning, async () => {
                        const res = await ubusApi.getMihomoConfigRaw();
                        return Object.assign({}, res, { stdout: formatPrettyJson(res && res.stdout) });
                    })
                ),
                createConfigComboButton(
                    buttonsIDs.SERVICE_CONFIG,
                    _("Show service config"),
                    _("Show service config unsafe"),
                    actions.showRpc(_("Service config"), false, () => ubusApi.getServiceConfigRedacted()),
                    actions.showRpc(_("Service config unsafe"), unsafeConfigWarning, () => ubusApi.getServiceConfigRaw())
                )
            ])
        ]);

        const style = E("style", {}, `
            .jc-status-text-active { color:var(--success-color-high, #2f9e44); }
            .jc-status-text-warn { color:var(--warn-color-high, #f08c00); }
            .jc-status-text-inactive { color:var(--error-color-high, #f44336); }
            .jc-alert { margin-bottom:0.75rem; }
            .jc-top-grid { display:grid; grid-template-columns:minmax(0, 1.15fr) minmax(0, 1.15fr) minmax(0, 0.7fr); gap:0.75rem; margin-bottom:0.75rem; align-items:stretch; }
            .jc-kpi-grid { display:grid; grid-template-columns:minmax(0, 1.35fr) minmax(0, 1.35fr) minmax(0, 1fr) minmax(0, 0.7fr); gap:0.75rem; margin-bottom:1rem; align-items:stretch; }
            .jc-card, .jc-summary-body, .jc-summary-row, .jc-primary-actions { display:flex; }
            .jc-card, .jc-summary-body { flex-direction:column; }
            .jc-card { height:100%; padding:0.5em 0.65em; border:1px solid var(--border-color-medium, #d9d9d9); border-radius:0.375rem; background:var(--background-color-medium, #f6f6f6); box-sizing:border-box; min-width:0; }
            .jc-card-title { display:block; margin-bottom:0.5em; padding-bottom:0.25em; border-bottom:1px solid var(--border-color-medium, rgba(0,0,0,0.12)); }
            .jc-summary-body { gap:0.25em; }
            .jc-summary-row { flex-direction:row; justify-content:space-between; align-items:center; gap:0.4em; padding-bottom:0.25em; min-width:0; }
            .jc-summary-row:not(:last-child) { border-bottom:1px solid var(--border-color-medium, rgba(0,0,0,0.08)); }
            .jc-summary-key { color:var(--text-color-medium, #888); }
            .jc-summary-value { display:inline-flex; align-items:center; gap:0.35em; min-width:0; white-space:nowrap; font-variant-numeric:tabular-nums; }
            .jc-kpi-card { justify-content:space-between; gap:0.3rem; }
            .jc-kpi-head { display:flex; justify-content:space-between; align-items:baseline; gap:0.5rem; min-width:0; margin-bottom:0.35em; padding-bottom:0.25em; border-bottom:1px solid var(--border-color-medium, rgba(0,0,0,0.12)); }
            .jc-kpi-label { border:none; margin:0; padding:0; }
            .jc-kpi-sub { display:flex; justify-content:space-between; align-items:center; gap:0.4rem; color:var(--text-color-medium, #888); white-space:nowrap; overflow:hidden; text-overflow:ellipsis; font-variant-numeric:tabular-nums; }
            .jc-kpi-val { color:var(--text-color-high, inherit); }
            .jc-kpi-metrics { display:flex; flex-direction:column; gap:0.25em; }
            .jc-kpi-metric { display:flex; justify-content:space-between; align-items:center; gap:0.4em; padding-bottom:0.25em; min-width:0; }
            .jc-kpi-metric:not(:last-child) { border-bottom:1px solid var(--border-color-medium, rgba(0,0,0,0.08)); }
            .jc-kpi-plot { position:relative; width:100%; height:76px; margin-top:0.15rem; border-bottom:1px solid var(--border-color-medium, rgba(128,128,128,0.25)); background-image:linear-gradient(to bottom, transparent 49%, rgba(128,128,128,0.16) 50%, transparent 51%); background-repeat:no-repeat; }
            .jc-kpi-plot.is-empty::after { content:attr(data-empty-label); position:absolute; inset:0; display:flex; align-items:center; justify-content:center; color:var(--text-color-medium, #888); opacity:0.75; pointer-events:none; }
            .jc-kpi-canvas { width:100%; height:76px; }
            .jc-kpi-peak, .jc-kpi-time { position:absolute; top:1px; line-height:1; color:var(--text-color-medium, #888); opacity:0.85; pointer-events:none; font-variant-numeric:tabular-nums; z-index:2; }
            .jc-kpi-peak { right:2px; }
            .jc-kpi-time { left:2px; }
            .jc-traffic-inline { display:inline-flex; align-items:center; gap:0.35em; }
            .jc-traffic-up { color:var(--error-color-medium, #f44336); }
            .jc-traffic-down { color:var(--success-color-medium, #2f9e44); }
            .jc-traffic-sep { opacity:0.45; }
            .jc-dot { display:inline-block; width:7px; height:7px; border-radius:50%; margin-right:4px; vertical-align:middle; }
            .jc-dot-core { background:#0ca678; }
            .jc-dot-orch { background:#7048e8; }
            :root[data-darkmode="true"] .jc-dot-core { background:#20c997; }
            :root[data-darkmode="true"] .jc-dot-orch { background:#9775fa; }
            .jc-primary-actions { flex-wrap:wrap; gap:0.65em; margin:0.5em 0 0; }
            .jc-primary-actions button.cbi-button,
            .jc-primary-actions .cbi-dropdown.cbi-button { margin:0; }
            .jc-primary-actions .cbi-dropdown.cbi-button[disabled] { opacity:var(--disabled-opacity, 0.5); pointer-events:none; cursor:default; }
            .jc-primary-actions .cbi-dropdown.cbi-button.jc-face-disabled > ul:not(.dropdown) { opacity:0.55; cursor:default; }
            .jc-primary-actions .cbi-dropdown.cbi-button > ul.dropdown > li.jc-item-disabled { opacity:0.45; pointer-events:none; }
            .jc-modal-warning, .jc-modal-warning-text { color:var(--error-color-medium); }
            .jc-modal-warning-text, .jc-modal-actions { margin-top:1em; }
            .jc-modal-pre { max-height:28rem; overflow:auto; }
            .jc-modal-actions { text-align:right; }
            :root[data-darkmode="true"] .jc-card { border-color:var(--border-color-medium, rgba(255,255,255,0.08)); background:var(--background-color-high, rgba(255,255,255,0.04)); }
            :root[data-darkmode="true"] .jc-card-title,
            :root[data-darkmode="true"] .jc-kpi-head { border-color:var(--border-color-medium, rgba(255,255,255,0.08)); }
            @media (max-width:62.5rem) {
                .jc-top-grid { grid-template-columns:repeat(2, minmax(0, 1fr)); }
                .jc-top-grid > :last-child { grid-column:1 / -1; }
                .jc-kpi-grid { grid-template-columns:repeat(2, minmax(0, 1fr)); }
            }
            @media (max-width:37.5rem) {
                .jc-top-grid, .jc-kpi-grid { grid-template-columns:1fr; }
                .jc-top-grid > :last-child { grid-column:auto; }
            }
        `);

        visibilityChangeHandler = () => {
            if (document.hidden) {
                poller.stop();
                sockets.stop();
            } else {
                if (dynamicElements.currentRunning && dynamicElements.currentState === "running")
                    sockets.connect();
                poller.refresh().then((shouldContinue) => {
                    if (shouldContinue)
                        poller.schedule();
                });
            }
        };

        document.addEventListener("visibilitychange", visibilityChangeHandler);

        beforeUnloadHandler = () => {
            cleanup();
        };

        window.addEventListener("beforeunload", beforeUnloadHandler);

        requestAnimationFrame(() => {
            if (!document.body.contains(statusContainer)) {
                cleanup();
                return;
            }
            const initialStatus = {
                isAutostarting: results.infoIsAutostarting,
                isRunning: !!results.infoIsRunning,
                state: results.infoState,
                bypassed: !!results.infoBypassed,
                lastReloadError: results.infoLastReloadError,
                lastReloadAt: results.infoLastReloadAt,
                restarts: results.infoRestarts,
                orchestratorRssKb: results.infoOrchestratorRssKb,
                mihomoRssKb: results.infoMihomoRssKb,
                uptimeSeconds: results.infoUptimeSeconds,
                coreUptimeSeconds: results.infoCoreUptimeSeconds
            };
            updateStatusUI(dynamicElements, initialStatus, results.infoRuleCount, results.infoRulesetCount, results.infoConnectionCount);
            pushStatusMetrics(initialStatus, results.infoConnectionCount);
            charts.init().then((ok) => {
                if (ok && results.infoIsRunning)
                    charts.ensureSeeded();
            });
            poller.start();
            if (results.infoIsRunning && results.infoState === "running")
                sockets.connect();
        });

        return E("div", { class: "cbi-map" }, [
            style,
            statusContainer,
            serviceActionSection,
            maintenanceActionSection,
            configActionSection
        ]);
    }
});

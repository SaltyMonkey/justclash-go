"use strict";
"require baseclass";
"require view.justclash.api.ubus as ubusApi";
"require view.justclash.api.mihomo as mihomoApi";
"require view.justclash.lib.socket as socketRuntime";

const POLL_INTERVAL = 3000;
const RULES_REFRESH_INTERVAL = 60000;

const toNonNegativeInt = (value) =>
    Number.isSafeInteger(value) && value >= 0 ? value : 0;

const normalizeStatus = (raw) => {
    const isRunning = !!raw?.running;
    const rawState = typeof raw?.state === "string" ? raw.state.trim() : "";

    return {
        isRunning,
        isAutostarting: !!raw?.enabled,
        state: rawState || (isRunning ? "running" : "stopped"),
        bypassed: !!raw?.bypassed,
        uptimeSeconds: toNonNegativeInt(raw?.uptime_seconds),
        coreUptimeSeconds: toNonNegativeInt(raw?.core_uptime_seconds),
        restarts: toNonNegativeInt(raw?.restarts),
        lastReloadAt: typeof raw?.last_reload_at === "string" ? raw.last_reload_at : "",
        lastReloadError: typeof raw?.last_reload_error === "string" ? raw.last_reload_error : "",
        orchestratorRssKb: toNonNegativeInt(raw?.orchestrator_rss_kb),
        mihomoRssKb: toNonNegativeInt(raw?.mihomo_rss_kb)
    };
};

const fetchRuleCount = (token) =>
    mihomoApi.fetchRules(token)
        .then(data => Array.isArray(data?.rules) ? data.rules.length : null)
        .catch(() => null);

const fetchRulesetCount = (token) =>
    mihomoApi.fetchRuleProviders(token)
        .then((payload) => {
            const providers = payload && typeof payload === "object" && payload.providers && typeof payload.providers === "object"
                ? payload.providers
                : payload;
            return providers && typeof providers === "object" ? Object.keys(providers).length : null;
        })
        .catch(() => null);

const fetchConnectionCount = (token) =>
    mihomoApi.fetchConnectionCount(token)
        .then(data => Number.isSafeInteger(data?.count) && data.count >= 0 ? data.count : null)
        .catch(() => null);

const parseSocketPayload = (event) => {
    try {
        return JSON.parse(event.data);
    } catch {
        return null;
    }
};

const createPoller = ({ token, initialStatus, initialRuleCount = null, initialRulesetCount = null, isMounted, onUpdate, onInactive, interval = POLL_INTERVAL }) => {
    let timer = null;
    let updating = false;
    let ruleCount = initialRuleCount;
    let rulesetCount = initialRulesetCount;
    let previous = initialStatus;
    let lastRulesRefresh = previous?.isRunning && previous.state === "running" ? Date.now() : null;

    const stop = () => {
        if (timer !== null) {
            clearTimeout(timer);
            timer = null;
        }
    };

    const refresh = async ({ forceRulesRefresh = false } = {}) => {
        if (forceRulesRefresh)
            lastRulesRefresh = null;

        if (updating || document.hidden || !isMounted())
            return true;

        updating = true;

        try {
            let status;
            try {
                status = await ubusApi.getStatus();
            } catch {
                if (!await ubusApi.isSessionAlive()) {
                    onInactive();
                    return false;
                }
                return true;
            }
            if (document.hidden || !isMounted())
                return true;
            const parsed = normalizeStatus(status);
            if (previous && (parsed.lastReloadAt !== previous.lastReloadAt ||
                parsed.restarts !== previous.restarts || parsed.coreUptimeSeconds < previous.coreUptimeSeconds))
                lastRulesRefresh = null;
            previous = parsed;
            const isRunning = parsed.isRunning;
            let connectionCount = 0;

            if (!isRunning) {
                ruleCount = 0;
                rulesetCount = 0;
                lastRulesRefresh = null;
            } else if (parsed.state !== "running") {
                ruleCount = null;
                rulesetCount = null;
                lastRulesRefresh = null;
                connectionCount = null;
            } else {
                // Count only; the full connection list has its own page for a reason.
                const countRequest = fetchConnectionCount(token);
                if (lastRulesRefresh === null || Date.now() - lastRulesRefresh >= RULES_REFRESH_INTERVAL) {
                    // A failed request still consumes this refresh interval.
                    lastRulesRefresh = Date.now();
                    [ruleCount, rulesetCount] = await Promise.all([
                        fetchRuleCount(token),
                        fetchRulesetCount(token)
                    ]);
                }
                connectionCount = await countRequest;
            }

            requestAnimationFrame(() => {
                if (isMounted())
                    onUpdate({
                        ...parsed,
                        ruleCount,
                        rulesetCount,
                        connectionCount
                    });
            });

            return true;
        } finally {
            updating = false;
        }
    };

    const schedule = () => {
        if (timer !== null || document.hidden || !isMounted())
            return;

        timer = setTimeout(async () => {
            timer = null;

            if (!isMounted()) {
                onInactive();
                return;
            }

            const shouldContinue = await refresh();
            if (shouldContinue)
                schedule();
        }, interval);
    };

    const start = () => {
        stop();
        schedule();
    };

    return { start, stop, refresh, schedule };
};

const createSockets = ({ token, target, containerCheck, onTraffic, onInactive }) =>
    socketRuntime.createConnector({
        target,
        isMounted: containerCheck,
        onInactive,
        open: ({ guard }) => {
            const cleanups = [];

            cleanups.push(mihomoApi.createTrafficWebSocket({
                token,
                containerCheck,
                onMessage: guard((event) => {
                    const data = parseSocketPayload(event);
                    if (data)
                        onTraffic(data);
                })
            }));

            return () => cleanups.forEach(cleanup => cleanup());
        }
    });

return baseclass.extend({
    normalizeStatus,
    fetchRuleCount,
    fetchRulesetCount,
    fetchConnectionCount,
    createPoller,
    createSockets
});

"use strict";
"require baseclass";

const WINDOW_SIZE = 60;
const PLOT_HEIGHT = 76;

let uplotLoadPromise = null;

const loadStylesheet = () => {
    if (document.querySelector("link[data-jc-uplot]"))
        return;

    const link = document.createElement("link");
    link.rel = "stylesheet";
    link.href = L.resource("view/justclash/vendor/uPlot.min.css");
    link.setAttribute("data-jc-uplot", "1");
    document.head.appendChild(link);
};

const loadUPlot = () => {
    if (window.uPlot)
        return Promise.resolve(window.uPlot);

    if (uplotLoadPromise)
        return uplotLoadPromise;

    loadStylesheet();

    uplotLoadPromise = new Promise((resolve, reject) => {
        const script = document.createElement("script");
        script.src = L.resource("view/justclash/vendor/uPlot.iife.min.js");
        script.async = true;
        script.onload = () => {
            if (window.uPlot)
                resolve(window.uPlot);
            else {
                uplotLoadPromise = null;
                reject(new Error("uPlot global unavailable after script load."));
            }
        };
        script.onerror = () => {
            uplotLoadPromise = null;
            reject(new Error("Failed to load vendored uPlot script."));
        };
        document.head.appendChild(script);
    });

    return uplotLoadPromise;
};

const readTheme = () => {
    const s = getComputedStyle(document.documentElement);
    const isDark = document.documentElement.getAttribute("data-darkmode") === "true";

    return {
        up: s.getPropertyValue("--error-color-medium").trim() || "#e03131",
        down: s.getPropertyValue("--success-color-medium").trim() || "#2f9e44",
        core: s.getPropertyValue("--primary-color-medium").trim() || "#228be6",
        memCore: isDark ? "#20c997" : "#0ca678",
        memOrch: isDark ? "#9775fa" : "#7048e8",
        upFill: isDark ? "rgba(255, 107, 107, 0.16)" : "rgba(224, 49, 49, 0.12)",
        downFill: isDark ? "rgba(81, 207, 102, 0.18)" : "rgba(47, 158, 68, 0.14)",
        memCoreFill: isDark ? "rgba(32, 201, 151, 0.22)" : "rgba(12, 166, 120, 0.18)",
        memOrchFill: isDark ? "rgba(151, 117, 250, 0.28)" : "rgba(112, 72, 232, 0.22)",
        connFill: isDark ? "rgba(77, 171, 247, 0.18)" : "rgba(34, 139, 230, 0.14)"
    };
};

const createRing = (capacity, seriesCount) => {
    const ts = [];
    const series = [];
    for (let i = 0; i < seriesCount; i++)
        series.push([]);

    const push = (values) => {
        const now = Math.floor(Date.now() / 1000);
        const nextTs = ts.length > 0 ? Math.max(now, ts[ts.length - 1] + 1) : now;
        ts.push(nextTs);
        for (let i = 0; i < seriesCount; i++) {
            const v = Number(values[i]);
            series[i].push(Number.isFinite(v) && v >= 0 ? v : 0);
        }
        if (ts.length > capacity) {
            ts.shift();
            for (let i = 0; i < seriesCount; i++)
                series[i].shift();
        }
        return nextTs;
    };

    const seedZeros = (stepSec) => {
        clear();
        const now = Math.floor(Date.now() / 1000);
        const start = now - (capacity - 1) * stepSec;
        for (let k = 0; k < capacity; k++) {
            ts.push(start + k * stepSec);
            for (let i = 0; i < seriesCount; i++)
                series[i].push(0);
        }
    };

    const pushAt = (stamp, values) => {
        ts.push(stamp);
        for (let i = 0; i < seriesCount; i++) {
            const v = Number(values[i]);
            series[i].push(Number.isFinite(v) && v >= 0 ? v : 0);
        }
        if (ts.length > capacity) {
            ts.shift();
            for (let i = 0; i < seriesCount; i++)
                series[i].shift();
        }
    };

    const clear = () => {
        ts.length = 0;
        for (let i = 0; i < seriesCount; i++)
            series[i].length = 0;
    };

    const data = () => [ts, ...series];
    const length = () => ts.length;

    return { ts, series, push, pushAt, seedZeros, clear, data, length };
};

const createMiniPlot = ({ container, getSeries, minMaxY, onHover }) => {
    let plot = null;
    let lastData = [[]];

    const build = (data) => {
        if (!window.uPlot || !container)
            return;

        if (plot) {
            plot.destroy();
            plot = null;
        }

        const width = Math.max(120, container.clientWidth || 0);
        const opts = {
            width,
            height: PLOT_HEIGHT,
            legend: { show: false },
            axes: [{ show: false }, { show: false }],
            padding: [18, 0, 4, 0],
            cursor: {
                y: false,
                drag: { x: false, y: false },
                points: { size: 5 }
            },
            scales: {
                x: { time: true },
                y: {
                    range: (_u, _min, max) => [0, Math.max(minMaxY, (max || 0) * 1.15)]
                }
            },
            series: [{}, ...getSeries(readTheme())],
            hooks: {
                setCursor: [(u) => {
                    if (onHover)
                        onHover(u.cursor.idx);
                }]
            }
        };

        lastData = data;
        plot = new window.uPlot(opts, data, container);
    };

    const setData = (data) => {
        lastData = data;
        if (!plot)
            return;
        if (!data[0] || data[0].length === 0) {
            build(data);
            return;
        }
        plot.setData(data, true);
    };

    const resize = () => {
        if (plot && container && container.clientWidth > 0)
            plot.setSize({ width: container.clientWidth, height: PLOT_HEIGHT });
    };

    const isHovering = () => !!(plot && plot.cursor && plot.cursor.idx !== null && plot.cursor.idx !== undefined);

    const destroy = () => {
        if (plot) {
            plot.destroy();
            plot = null;
        }
    };

    return {
        build,
        setData,
        rebuild: () => build(lastData),
        resize,
        isHovering,
        destroy
    };
};

const createDashboardCharts = ({
    speedEl,
    memEl,
    connEl,
    onSpeedUpdate,
    onMemUpdate,
    onConnUpdate,
    isMounted
}) => {
    const speedRing = createRing(WINDOW_SIZE, 2);
    const memRing = createRing(WINDOW_SIZE, 2); // [totalBytes, orchBytes]
    const connRing = createRing(WINDOW_SIZE, 1);

    let destroyed = false;
    let resizeObserver = null;
    let themeObserver = null;

    const emitSpeed = (idx) => {
        if (!onSpeedUpdate)
            return;
        const len = speedRing.length();
        if (len === 0) {
            onSpeedUpdate({ empty: true, hovering: false });
            return;
        }
        const hovering = idx !== null && idx !== undefined && idx >= 0 && idx < len;
        const i = hovering ? idx : len - 1;
        let peak = 0;
        for (let k = 0; k < len; k++) {
            if (speedRing.series[0][k] > peak) peak = speedRing.series[0][k];
            if (speedRing.series[1][k] > peak) peak = speedRing.series[1][k];
        }
        onSpeedUpdate({
            empty: false,
            hovering,
            ts: speedRing.ts[i],
            down: speedRing.series[0][i],
            up: speedRing.series[1][i],
            peak
        });
    };

    const emitMem = (idx) => {
        if (!onMemUpdate)
            return;
        const len = memRing.length();
        if (len === 0) {
            onMemUpdate({ empty: true, hovering: false });
            return;
        }
        const hovering = idx !== null && idx !== undefined && idx >= 0 && idx < len;
        const i = hovering ? idx : len - 1;
        let peak = 0;
        for (let k = 0; k < len; k++) {
            if (memRing.series[0][k] > peak) peak = memRing.series[0][k];
        }
        const total = memRing.series[0][i];
        const orch = memRing.series[1][i];
        onMemUpdate({
            empty: false,
            hovering,
            ts: memRing.ts[i],
            total,
            orch,
            core: Math.max(0, total - orch),
            peak
        });
    };

    const emitConn = (idx) => {
        if (!onConnUpdate)
            return;
        const len = connRing.length();
        if (len === 0) {
            onConnUpdate({ empty: true, hovering: false });
            return;
        }
        const hovering = idx !== null && idx !== undefined && idx >= 0 && idx < len;
        const i = hovering ? idx : len - 1;
        let peak = 0;
        for (let k = 0; k < len; k++) {
            if (connRing.series[0][k] > peak) peak = connRing.series[0][k];
        }
        onConnUpdate({
            empty: false,
            hovering,
            ts: connRing.ts[i],
            count: connRing.series[0][i],
            peak
        });
    };

    const speedPlot = createMiniPlot({
        container: speedEl,
        minMaxY: 1024,
        getSeries: (c) => [
            { stroke: c.down, width: 1.5, fill: c.downFill, points: { show: false } },
            { stroke: c.up, width: 1.5, fill: c.upFill, points: { show: false } }
        ],
        onHover: emitSpeed
    });

    const memPlot = createMiniPlot({
        container: memEl,
        minMaxY: 16 * 1024 * 1024,
        getSeries: (c) => [
            { stroke: c.memCore, width: 1.5, fill: c.memCoreFill, points: { show: false } },
            { stroke: c.memOrch, width: 1.5, fill: c.memOrchFill, points: { show: false } }
        ],
        onHover: emitMem
    });

    const connPlot = createMiniPlot({
        container: connEl,
        minMaxY: 10,
        getSeries: (c) => [
            { stroke: c.core, width: 1.5, fill: c.connFill, points: { show: false } }
        ],
        onHover: emitConn
    });

    const init = async () => {
        try {
            await loadUPlot();
        } catch (err) {
            console.error(err);
            return false;
        }
        if (destroyed || (isMounted && !isMounted()))
            return false;

        speedPlot.build(speedRing.data());
        memPlot.build(memRing.data());
        connPlot.build(connRing.data());

        if (typeof ResizeObserver === "function") {
            resizeObserver = new ResizeObserver(() => {
                if (destroyed)
                    return;
                speedPlot.resize();
                memPlot.resize();
                connPlot.resize();
            });
            if (speedEl) resizeObserver.observe(speedEl);
            if (memEl) resizeObserver.observe(memEl);
            if (connEl) resizeObserver.observe(connEl);
        }

        if (typeof MutationObserver === "function") {
            themeObserver = new MutationObserver(() => {
                if (destroyed)
                    return;
                speedPlot.rebuild();
                memPlot.rebuild();
                connPlot.rebuild();
            });
            themeObserver.observe(document.documentElement, {
                attributes: true,
                attributeFilter: ["data-darkmode"]
            });
        }

        return true;
    };

    const pushTraffic = (upBytesPerSec, downBytesPerSec) => {
        speedRing.push([downBytesPerSec, upBytesPerSec]);
        speedPlot.setData(speedRing.data());
        if (!speedPlot.isHovering())
            emitSpeed(null);
    };

    const pushMemory = (coreRssBytes, orchRssBytes) => {
        const core = Number.isFinite(coreRssBytes) && coreRssBytes > 0 ? coreRssBytes : 0;
        const orch = Number.isFinite(orchRssBytes) && orchRssBytes > 0 ? orchRssBytes : 0;
        const values = [core + orch, orch];
        if (memRing.length() === 0 && core + orch > 0) {
            const now = Math.floor(Date.now() / 1000);
            memRing.pushAt(now - 3, values);
        }
        memRing.push(values);
        memPlot.setData(memRing.data());
        if (!memPlot.isHovering())
            emitMem(null);
    };

    const ensureSeeded = () => {
        if (speedRing.length() === 0) {
            speedRing.seedZeros(1);
            speedPlot.setData(speedRing.data());
            if (!speedPlot.isHovering())
                emitSpeed(null);
        }
        if (connRing.length() === 0) {
            connRing.seedZeros(3);
            connPlot.setData(connRing.data());
            if (!connPlot.isHovering())
                emitConn(null);
        }
    };

    const pushConnections = (count) => {
        if (!Number.isSafeInteger(count) || count < 0)
            return;
        connRing.push([count]);
        connPlot.setData(connRing.data());
        if (!connPlot.isHovering())
            emitConn(null);
    };

    const reset = () => {
        if (speedRing.length() === 0 && memRing.length() === 0 && connRing.length() === 0)
            return;
        speedRing.clear();
        memRing.clear();
        connRing.clear();
        speedPlot.setData([[], [], []]);
        memPlot.setData([[], [], []]);
        connPlot.setData([[], []]);
        emitSpeed(null);
        emitMem(null);
        emitConn(null);
    };

    const destroy = () => {
        destroyed = true;
        if (resizeObserver) {
            resizeObserver.disconnect();
            resizeObserver = null;
        }
        if (themeObserver) {
            themeObserver.disconnect();
            themeObserver = null;
        }
        speedPlot.destroy();
        memPlot.destroy();
        connPlot.destroy();
    };

    return {
        init,
        ensureSeeded,
        pushTraffic,
        pushMemory,
        pushConnections,
        reset,
        destroy
    };
};

return baseclass.extend({
    loadUPlot,
    createDashboardCharts
});

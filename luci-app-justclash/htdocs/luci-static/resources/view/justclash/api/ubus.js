"use strict";
"require baseclass";
"require rpc";

const callSystemBoard = rpc.declare({
    object: "system",
    method: "board",
    params: [],
    expect: { "": {} }
});

const callSessionAccess = rpc.declare({
    object: "session",
    method: "access",
    params: ["scope", "object", "function"],
    expect: { access: false }
});

const callStatus = rpc.declare({
    object: "justclash",
    method: "status",
    params: []
});

const callVersions = rpc.declare({
    object: "justclash",
    method: "versions",
    params: []
});

const declareAction = (method, params = []) => rpc.declare({
    object: "justclash",
    method,
    params,
    timeout: 300000
});

const callStart = declareAction("start");
const callStop = declareAction("stop");
const callRestart = declareAction("restart");
const callCoreRestart = declareAction("core_restart");
const callReload = declareAction("reload");
const callRepair = declareAction("repair");
const callBypass = declareAction("bypass", ["enabled"]);
const callBackup = declareAction("backup");
const callEnable = declareAction("enable");
const callDisable = declareAction("disable");
const callDiag = declareAction("diag");
const callDiagUnsafe = declareAction("diag_unsafe");
const callConfigShowRedacted = declareAction("config_show_redacted", ["target"]);
const callConfigShowRaw = declareAction("config_show_raw", ["target"]);
const callServiceLogs = declareAction("logs", ["lines"]);
const callResourcesUpdate = declareAction("resources_update", ["target"]);

const assertSuccess = (result) => {
    if (!result || result.code !== 0)
        throw new Error(result && result.stdout ? result.stdout : _("JustClash RPC call failed."));

    return result;
};

return baseclass.extend({
    async getStatus() {
        return assertSuccess(await callStatus());
    },

    async getVersions() {
        return assertSuccess(await callVersions());
    },

    async start() {
        return assertSuccess(await callStart());
    },

    async stop() {
        return assertSuccess(await callStop());
    },

    async restart() {
        return assertSuccess(await callRestart());
    },

    async coreRestart() {
        return assertSuccess(await callCoreRestart());
    },

    async reload() {
        return assertSuccess(await callReload());
    },

    async repair() {
        return assertSuccess(await callRepair());
    },

    async setBypass(enabled) {
        return assertSuccess(await callBypass(!!enabled));
    },

    async backup() {
        return assertSuccess(await callBackup());
    },

    async enable() {
        return assertSuccess(await callEnable());
    },

    async disable() {
        return assertSuccess(await callDisable());
    },

    async diag() {
        return assertSuccess(await callDiag());
    },

    async diagUnsafe() {
        return assertSuccess(await callDiagUnsafe());
    },

    async getMihomoConfigRedacted() {
        return assertSuccess(await callConfigShowRedacted("mihomo"));
    },

    async getMihomoConfigRaw() {
        return assertSuccess(await callConfigShowRaw("mihomo"));
    },

    async getServiceConfigRedacted() {
        return assertSuccess(await callConfigShowRedacted("service"));
    },

    async getServiceConfigRaw() {
        return assertSuccess(await callConfigShowRaw("service"));
    },

    async getServiceLogs(lines) {
        return assertSuccess(await callServiceLogs(lines));
    },

    async updateCore() {
        return assertSuccess(await callResourcesUpdate("core"));
    },

    async updateData() {
        return assertSuccess(await callResourcesUpdate("data"));
    },

    async getSystemBoard() {
        return callSystemBoard();
    },

    async canAccess(scope, object, func) {
        try {
            return !!(await callSessionAccess(scope, object, func));
        } catch {
            return false;
        }
    },

    async isSessionAlive() {
        const alive = await this.canAccess("ubus", "justclash", "status");
        return alive;
    }
});

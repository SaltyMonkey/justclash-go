"use strict";
"require baseclass";

const MAX_LOCATION_LENGTH = 4096;
const MAX_AUTH_LENGTH = 4096;
const CONTROL_CHARACTERS = /[\x00-\x1F\x7F]/;
const LOCAL_EXTENSIONS = {
    domain: [".mrs", ".txt", ".list", ".lst", ".yaml", ".yml"],
    ipcidr: [".txt", ".list", ".lst"]
};

const createEmptyRule = () => ({
    name: "",
    id: "",
    type: "domain",
    format: "mrs",
    url: "",
    auth: ""
});

const inferFormat = (type, location) => {
    if (type === "ipcidr")
        return "text";

    let path = location;
    if (/^https?:\/\//i.test(location)) {
        try {
            path = new URL(location).pathname;
        } catch {
            path = "";
        }
    }
    return /\.(txt|list|lst)$/i.test(path)
        ? "text" : /\.ya?ml$/i.test(path) ? "yaml" : "mrs";
};

const parse = (content) => {
    if (!content || !String(content).trim())
        return [];

    let parsed;
    try {
        parsed = JSON.parse(content);
    } catch {
        return [];
    }

    if (!Array.isArray(parsed))
        return [];

    return parsed
        .filter(item => item && typeof item === "object" && !Array.isArray(item))
        .map((item) => {
            const name = String(item.name || "").trim();
            const id = String(item.id || "").trim();
            const type = item.type === "ipcidr" ? "ipcidr" : "domain";
            const url = String(item.url || "").trim();
            const format = String(item.format || "").trim() || inferFormat(type, url);
            const auth = String(item.auth || "").trim();

            return {
                name,
                id,
                type,
                format,
                url,
                auth
            };
        })
        .filter(rule => rule.name && rule.id);
};

const serialize = (rule) => {
    const type = rule.type === "ipcidr" ? "ipcidr" : "domain";
    const url = String(rule.url || "").trim();
    const entry = {
        name: String(rule.name || "").trim(),
        id: String(rule.id || "").trim(),
        type,
        format: inferFormat(type, url),
        url
    };
    const auth = String(rule.auth || "").trim();

    if (auth)
        entry.auth = auth;

    return entry;
};

const serializeList = (rules) => JSON.stringify(rules.map(serialize), null, 2) + "\n";

const validateReadableName = (value) => {
    if (!value || value.trim() === "")
        return _("Readable name is required.");

    if (!/^[a-zA-Z\u0430-\u044f\u0410-\u042f\u0451\u04010-9_\s-]+$/.test(value))
        return _("Readable name contains invalid characters. Only letters, numbers, spaces, underscores, and dashes are allowed.");

    return true;
};

const validateRulesetLocation = (value, type) => {
    const val = value ? value.trim() : "";

    if (!val)
        return _("URL / Local Path is required.");

    if (!Object.prototype.hasOwnProperty.call(LOCAL_EXTENSIONS, type))
        return _("Unsupported ruleset type.");

    if (val.length > MAX_LOCATION_LENGTH)
        return _("URL / Local Path must not exceed %d characters.").format(MAX_LOCATION_LENGTH);

    if (CONTROL_CHARACTERS.test(val))
        return _("URL / Local Path cannot contain control characters.");

    if (/^https?:\/\//i.test(val)) {
        try {
            const url = new URL(val);

            if (url.protocol !== "https:"
                || !url.hostname
                || url.username
                || url.password)
                return _("Use an HTTPS URL without embedded credentials.");

            if (type === "ipcidr"
                && !LOCAL_EXTENSIONS.ipcidr.some(extension => url.pathname.toLowerCase().endsWith(extension)))
                return _("IP CIDR ruleset URL must end with .txt, .list or .lst.");

            return true;
        } catch {
            return _("Invalid HTTPS URL.");
        }
    }

    if (!val.startsWith("/"))
        return _("URL / Local Path must be an HTTPS URL or an absolute path.");

    if (val.includes("//")
        || /(^|\/)\.{1,2}(\/|$)/.test(val)
        || /[\s"'`$;&|<>\\]/.test(val))
        return _("Local path contains unsafe characters or path segments.");

    const lowerPath = val.toLowerCase();
    const allowedExtensions = LOCAL_EXTENSIONS[type];

    if (!allowedExtensions.some(extension => lowerPath.endsWith(extension)))
        return type === "domain"
            ? _("Domain ruleset local path must end with .mrs, .txt, .list, .lst, .yaml or .yml.")
            : _("IP CIDR ruleset local path must end with .txt, .list or .lst.");

    return true;
};

const validateAuth = (value) => {
    const val = value ? value.trim() : "";

    if (!val)
        return true;

    if (val.length > MAX_AUTH_LENGTH)
        return _("Authorization must not exceed %d characters.").format(MAX_AUTH_LENGTH);

    if (CONTROL_CHARACTERS.test(val))
        return _("Authorization cannot contain control characters.");

    return true;
};

return baseclass.extend({
    createEmptyRule,
    parse,
    serialize,
    serializeList,
    validateReadableName,
    validateRulesetLocation,
    validateAuth
});

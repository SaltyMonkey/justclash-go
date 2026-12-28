"use strict";
"require view";
"require ui";
"require uci";
"require view.justclash.common as common";
"require view.justclash.api.fs as fsApi";
"require view.justclash.components.proxy_bulk_import as proxyBulkImport";
"require view.justclash.components.multiline_list as multilineList";
"require view.justclash.lib.form as formConstants";
"require view.justclash.lib.routing as routingOptions";
"require form";
"require validation";
"require tools.widgets as widgets";

const JSON_OBJECT_ROWS = 10;
const RULES_SUMMARY_WIDTH = "24%";

// CIDR checks need a boolean result, not a DOM field to decorate.
const cidrValidator = validation.create(null, "cidr", false);
cidrValidator.assert = condition => !!condition;

const RoutingList = multilineList.Value.extend({
    rows: 4,
    parseEntries(value) {
        return multilineList.Value.prototype.parseEntries.call(this, value).map(entry => entry.toLowerCase());
    },
    renderWidget(sectionId, optionIndex, cfgvalue) {
        return multilineList.Value.prototype.renderWidget.call(this, sectionId, optionIndex, cfgvalue);
    }
});

const DomainSuffixList = RoutingList.extend({
    validateEntry(value) {
        return common.isValidDomainSuffix(value);
    }
});

const CidrList = RoutingList.extend({
    validateEntry(value) {
        return cidrValidator.apply("cidr", value) ? true : _("Invalid IPv4 or IPv6 CIDR.");
    }
});

const destinationPortValidator = validation.create(null, "portrange", false);
destinationPortValidator.assert = condition => !!condition;

const DestinationPortList = RoutingList.extend({
    validateEntry(value) {
        return destinationPortValidator.apply("portrange", value) ? true : _("Invalid port or port range (0-65535).");
    }
});

const configureRulesetChoices = (option, rulesets) => {
    rulesets.forEach((item) => {
        option.value(item.yamlName, item.name);
    });
};

const stripTrailingColon = (text) => text.replace(/[:：]\s*$/, "");

const readRuleValues = (sectionId, optionName) => {
    if (!optionName)
        return [];
    const raw = uci.get(common.binName, sectionId, optionName);
    if (raw === null || raw === undefined)
        return [];
    const list = Array.isArray(raw) ? raw : [raw];
    const out = [];
    list.forEach((entry) => {
        if (typeof entry !== "string")
            return;
        entry.split(/\s+/).forEach((part) => {
            if (part)
                out.push(part);
        });
    });
    return out;
};

const buildRulesSummary = (sectionId, spec) => {
    const rulesets = readRuleValues(sectionId, spec.rulesets);
    const geosite = readRuleValues(sectionId, spec.geosite);
    const geoip = readRuleValues(sectionId, spec.geoip);
    const domains = readRuleValues(sectionId, spec.domains);
    const destIP = readRuleValues(sectionId, spec.destIP);
    const srcIP = readRuleValues(sectionId, spec.srcIP);
    const udpPorts = readRuleValues(sectionId, spec.udpPorts);
    const tcpPorts = readRuleValues(sectionId, spec.tcpPorts);

    const groups = [
        { label: _("Rulesets"), items: rulesets, isRuleset: true },
        { label: _("Geosite"), items: geosite },
        { label: _("GeoIP"), items: geoip },
        { label: stripTrailingColon(_("Domain suffix:")), items: domains },
        { label: _("IP CIDR"), items: destIP },
        { label: stripTrailingColon(_("Source IP CIDR:")), items: srcIP },
        { label: stripTrailingColon(_("UDP destination ports:")), items: udpPorts },
        { label: stripTrailingColon(_("TCP destination ports:")), items: tcpPorts }
    ].filter((group) => group.items.length > 0);

    const chips = [];
    if (rulesets.length > 0)
        chips.push({ text: _("Rulesets: %d").format(rulesets.length), cls: "jc-type-badge" });
    const geoCount = geosite.length + geoip.length;
    if (geoCount > 0)
        chips.push({ text: _("Geo: %d").format(geoCount), cls: "jc-type-badge jc-default-badge" });
    if (domains.length > 0)
        chips.push({ text: _("Domains: %d").format(domains.length), cls: "jc-type-badge jc-interface-badge" });
    const ipCount = destIP.length + srcIP.length;
    if (ipCount > 0)
        chips.push({ text: _("IP: %d").format(ipCount), cls: "jc-type-badge jc-rules-ip-badge" });
    const portCount = udpPorts.length + tcpPorts.length;
    if (portCount > 0)
        chips.push({ text: _("Ports: %d").format(portCount), cls: "jc-type-badge jc-rules-port-badge" });

    return { groups, chips };
};

const showRulesModal = (title, groups, rulesetsById) => {
    const body = E("div", { class: "jc-rules-modal-body" }, groups.map((group) => {
        const listEl = group.isRuleset
            ? E("ul", { class: "jc-rules-modal-list" }, group.items.map((id) => {
                const entry = rulesetsById.get(id);
                if (!entry) {
                    return E("li", { class: "jc-rules-modal-ruleset" }, [
                        E("code", { class: "jc-rules-chip" }, id),
                        E("span", { class: "jc-rules-modal-badge jc-rules-modal-badge-warn" }, _("Unknown"))
                    ]);
                }
                const typeLabel = entry.type === "ipcidr"
                    ? "IP"
                    : (typeof entry.type === "string" && entry.type ? entry.type.toUpperCase() : "");
                const rowChildren = [
                    E("span", { class: "jc-rules-modal-name" }, entry.name),
                    E("code", { class: "jc-rules-chip" }, id)
                ];
                if (typeLabel)
                    rowChildren.push(E("span", { class: "jc-rules-modal-badge" }, typeLabel));
                return E("li", { class: "jc-rules-modal-ruleset" }, rowChildren);
            }))
            : E("div", { class: "jc-rules-modal-chips" }, group.items.map((val) =>
                E("code", { class: "jc-rules-chip" }, val)
            ));

        return E("div", { class: "jc-rules-modal-group" }, [
            E("div", { class: "jc-rules-modal-heading" }, [
                E("strong", {}, group.label),
                " ",
                E("span", { class: "jc-rules-modal-count" }, `(${group.items.length})`)
            ]),
            listEl
        ]);
    }));

    ui.showModal(_("Rules: %s").format(title), [
        body,
        E("div", { class: "right" }, [
            E("button", {
                type: "button",
                class: "cbi-button cbi-button-neutral",
                click: ui.hideModal
            }, _("Close"))
        ])
    ]);
};

const addRulesSummaryColumn = (section, tab, spec, rulesetsById, width) => {
    const col = section.taboption(tab, form.DummyValue, "_rules_summary", _("Rules"));
    if (width)
        col.width = width;
    col.modalonly = false;
    col.textvalue = function (sectionId) {
        const { groups, chips } = buildRulesSummary(sectionId, spec);
        if (chips.length === 0)
            return E("em", { class: "jc-rules-empty", title: _("No rules configured") }, "—");

        const title = spec.title || uci.get(common.binName, sectionId, "name") || sectionId;
        const summaryText = chips.map((chip) => chip.text).join(" · ");
        return E("button", {
            type: "button",
            class: "jc-rules-summary-btn",
            title: summaryText,
            "aria-label": _("Rules: %s").format(title) + " — " + summaryText,
            click: (ev) => {
                ev.preventDefault();
                ev.stopPropagation();
                showRulesModal(title, groups, rulesetsById);
            }
        }, chips.map((chip) => E("span", { class: chip.cls }, chip.text)));
    };
    return col;
};

return view.extend({
    async load() {
        const dedupeByYamlName = (items) => {
            const seen = new Set();
            return items.filter(item => {
                if (seen.has(item.yamlName)) return false;
                seen.add(item.yamlName);
                return true;
            });
        };

        const loadCliDefaults = () =>
            fetch(L.resource("view/justclash/cli_defaults.json"))
                .then(res => {
                    if (!res.ok)
                        throw new Error(_("Failed to load cli_defaults.json"));
                    return res.json();
                });

        const [
            builtInRules,
            userRules,
            builtInBlockRules,
            userBlockRules,
            cliDefaults,
            uciLoaded
        ] = await Promise.all([
            fsApi.readNameYamlEntries(common.rulesetsFilePath),
            fsApi.readNameYamlEntries(common.userRulesetsFilePath),
            fsApi.readNameYamlEntries(common.blockRulesetsFilePath),
            fsApi.readNameYamlEntries(common.userBlockRulesetsFilePath),
            loadCliDefaults(),
            uci.load(common.binName).then(() => true, () => false)
        ]);

        const rulesetsItems = dedupeByYamlName([...builtInRules, ...userRules]);
        const blockRulesetsItems = dedupeByYamlName([...builtInBlockRules, ...userBlockRules]);
        const geoDataMode = uciLoaded
            ? uci.get(common.binName, "proxy", "geodata_mode") === "1"
            : false;

        return {
            rulesetsItems,
            blockRulesetsItems,
            cliDefaults,
            geoDataMode
        };
    },
    render(result) {
        let m, s, s2, spp, s4, o, tabname;

        const primitives = formConstants.boolean;
        const datatypes = formConstants.datatypes;
        const providerDefaults = result.cliDefaults.provider;
        const proxyDefaults = result.cliDefaults.proxy;
        const groupDefaults = result.cliDefaults.group;
        const rulesetsById = new Map(result.rulesetsItems.map((item) => [item.yamlName, item]));
        const blockRulesetsById = new Map(result.blockRulesetsItems.map((item) => [item.yamlName, item]));
        const outboundRulesSpec = {
            rulesets: "enabled_list",
            geosite: "enabled_geosite_list",
            geoip: "enabled_geoip_list",
            domains: "additional_domain_route",
            destIP: "additional_destip_route",
            srcIP: "additional_srcip_route",
            udpPorts: "additional_udp_dst_port_route",
            tcpPorts: "additional_tcp_dst_port_route"
        };
        const handleRoutingSave = function (callback, silent) {
            const configName = this.config;
            const entries = this.routingNames || ["proxies", "proxy_group", "proxy_provider"].flatMap(type =>
                uci.sections(configName, type).map(section => ({
                    type, sectionId: section[".name"], name: section.name
                })));
            // Retain original names if validation stops this save halfway through.
            this.routingNames = entries;

            return form.Map.prototype.save.call(this, () => {
                // Let the form finish writing before old field values get a vote.
                entries.forEach(({ type, sectionId, name }) => {
                    const value = uci.get(configName, sectionId, "name");
                    routingOptions.renameRoutingReferences(configName, type, name, value);
                });
                delete this.routingNames;
                return callback ? callback() : undefined;
            }, silent);
        };
        const handleRoutingModalOptions = function (section) {
            section.map.save = handleRoutingSave;
        };
        const handleRoutingRemove = function (sectionId) {
            const configName = this.map.config;
            const name = uci.get(configName, sectionId, "name");

            // Don't let an unsaved exit-rule field resurrect the deleted name.
            return this.map.save(() => {
                routingOptions.removeRoutingReferences(configName, this.sectiontype, name);
                this.map.data.remove(configName, sectionId);
            }, true);
        };

        m = new form.Map(common.binName);
        m.save = handleRoutingSave;
        spp = m.section(form.GridSection, "proxy_provider", _("Proxy provider:"),
            _("Download and refresh proxy nodes from subscription URLs. Add a provider to a group's Providers list to use its nodes for routing. 'Get subscription with' sets the download path. 'Override' changes the connection settings of the imported nodes."));
        spp.anonymous = true;
        spp.addremove = true;
        spp.nodescriptions = true;
        spp.cloneable = true;
        spp.sortable = true;
        spp.handleRemove = handleRoutingRemove;
        spp.addModalOptions = handleRoutingModalOptions;

        tabname = "proxyprovidersbasic_tab";
        spp.tab(tabname, _("Basic"));

        const proxyProviderOverrideTab = "proxyprovideroverride_tab";
        spp.tab(proxyProviderOverrideTab, _("Override"));

        o = spp.taboption(tabname, form.Flag, "enabled", _("Enabled"));
        o.width = "10%";
        o.description = _("Enable or disable this proxy provider without removing it.");
        o.default = providerDefaults.enabled;
        o.rmempty = false;
        o.editable = true;

        o = spp.taboption(tabname, form.DummyValue, "_subscription_type", _("Type"));
        o.width = "10%";
        o.modalonly = false;
        o.textvalue = function () {
            return E("span", { class: "jc-type-badge" }, "HTTP");
        };

        o = spp.taboption(tabname, form.DummyValue, "_provider_connection", _("Through:"));
        o.width = "10%";
        o.modalonly = false;
        o.textvalue = function (section_id) {
            const badges = [];
            for (const [option, label] of [["override_dialer_proxy", _("Connect through:")], ["override_interface_name", _("Bind to interface:")]]) {
                const value = uci.get(common.binName, section_id, option);
                if (typeof value === "string" && value.trim())
                    badges.push(E("span", { class: option === "override_interface_name" ? "jc-type-badge jc-interface-badge" : "jc-type-badge", title: label }, value.trim()));
            }
            return badges.length
                ? E("div", { class: "jc-connection-badges" }, badges)
                : E("span", { class: "jc-type-badge jc-default-badge" }, _("Default"));
        };

        o = spp.taboption(tabname, form.Value, "name", _("Name:"));
        o.description = _("Proxy provider name.");
        o.rmempty = false;
        o.cfgvalue = function (section_id) {
            const val = uci.get(common.binName, section_id, "name");
            if (val)
                return val;
            return common.generateRandomName();
        };
        o.validate = function (section_id, value) {
            return common.validateSimpleName(value);
        };

        o = spp.taboption(tabname, form.Value, "subscription", _("Subscription URL:"));
        o.placeholder = _("Example: %s").format("https://yourSubscriptionUrl");
        o.rmempty = false;
        o.validate = function (section_id, value) {
            return common.validateHttpUrl(value);
        };
        o.description = _("Your complete subscription URL with http:// or https://.");
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "proxy", _("Get subscription with:"));
        o.description = _("Use the selected proxy to get subscription data from the server.");
        o.value(common.endRuleOptions[0].value, common.endRuleOptions[0].text);
        o.default = providerDefaults.proxy;
        o.rmempty = false;
        o.validate = function (section_id, value) {
            return common.validateSimpleName(value);
        };
        routingOptions.makeDynamic(o, common.binName, [
            common.endRuleOptions[0],
            common.endRuleOptions[2]
        ]);
        o.modalonly = true;

        o = spp.taboption(proxyProviderOverrideTab, form.Value, "override_dialer_proxy", _("Connect through:"));
        o.description = _("Apply this dialer-proxy to nodes loaded from this provider. Leave empty to preserve each node's connection settings.");
        o.optional = true;
        routingOptions.makeDynamic(o, common.binName, []);
        o.validate = function (section_id, value) {
            if (value === "" || value === undefined || value === null) {
                return true;
            }
            return common.validateSimpleName(value);
        };
        o.modalonly = true;

        o = spp.taboption(proxyProviderOverrideTab, widgets.DeviceSelect, "override_interface_name", _("Bind to interface:"));
        o.description = _("Apply this interface binding to nodes loaded from this provider. Leave empty to preserve each node's interface setting.");
        o.optional = true;
        o.noaliases = true;
        o.nobridges = true;
        o.noinactive = false;
        o.multiple = false;
        o.filter = common.filterOutboundDeviceSelect;
        o.modalonly = true;

        o = spp.taboption(proxyProviderOverrideTab, form.Value, "override_routing_mark", _("Routing mark:"));
        o.description = _("Optional Linux fwmark applied to nodes loaded from this provider through Mihomo provider override. Leave empty to use node or global settings.") + " " +
            _("Example: 0x10000000 (268435456) for zapret2 with FILTER_MARK=0x10000000 enabled.");
        o.optional = true;
        o.rmempty = true;
        o.placeholder = _("Example: %s").format("268435456");
        o.validate = function (section_id, value) {
            return common.validateRoutingMark(value);
        };
        o.modalonly = true;

        o = spp.taboption(proxyProviderOverrideTab, form.ListValue, "override_ip_version", _("IP version override:"));
        o.description = _(
            "Override ip-version for all proxy nodes loaded from this provider."
        );
        common.defaultIPVersionValues.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = providerDefaults.override_ip_version;
        o.rmempty = false;
        o.modalonly = true;

        o = spp.taboption(proxyProviderOverrideTab, form.ListValue, "override_tfo", _("TFO override:"));
        o.description = _("Override TCP Fast Open (tfo) for all proxy nodes loaded from this provider. Leave unspecified to preserve each node's setting.");
        o.optional = true;
        o.rmempty = true;
        o.value("", _("-- unspecified --"));
        o.value("enable", _("Enable"));
        o.value("disable", _("Disable"));
        o.modalonly = true;

        o = spp.taboption(proxyProviderOverrideTab, form.Flag, "override_reality_mlkem768", _("Enable X25519-MLKEM768 for Reality:"));
        o.description = _("Enable X25519-MLKEM768 on provider nodes that already have Reality options.");
        o.default = providerDefaults.override_reality_mlkem768;
        o.rmempty = false;
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "update_interval", _("Update interval:"));
        o.rmempty = false;
        o.datatype = datatypes.UINTEGER;
        common.defaultProxyProviderUpdateIntervalSec.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = providerDefaults.update_interval;
        o.description = _("Time interval for subscription update checks in seconds. Presets show the equivalent duration in parentheses.");
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "size_limit", _("Size limit:"));
        o.description = _("Maximum download size in bytes. Presets show the equivalent size in MiB in parentheses. Use 0 to disable the limit.");
        o.datatype = datatypes.UINTEGER;
        common.defaultDownloadSizeLimits.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = providerDefaults.size_limit;
        o.rmempty = false;
        o.modalonly = true;

        tabname = "proxyproviderheaders_tab";
        spp.tab(tabname, _("Security"));

        o = spp.taboption(tabname, form.ListValue, "header_hwid", _("HWID support:"));
        o.value("-", _("Disable"));
        o.value("real", _("Real HWID"));
        o.value("spoofed", _("Spoofed HWID"));
        o.default = providerDefaults.header_hwid;
        o.rmempty = false;
        o.description = _("Send HWID data headers to server with proxy provider request. Select Disable if you don't need it.");
        o.editable = true;
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "header_hwid_custom", _("Spoofed HWID:"));
        o.depends("header_hwid", "spoofed");
        o.description = _("Enter your custom fake HWID here.");
        o.editable = true;
        o.rmempty = true;
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "header_os_custom", _("Spoofed OS:"));
        o.depends("header_hwid", "spoofed");
        o.description = _("Enter the OS name sent with the spoofed HWID.");
        o.editable = true;
        o.rmempty = true;
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "header_os_version_custom", _("Spoofed OS version:"));
        o.depends("header_hwid", "spoofed");
        o.description = _("Enter the OS version sent with the spoofed HWID.");
        o.editable = true;
        o.rmempty = true;
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "header_device_model_custom", _("Spoofed device model:"));
        o.depends("header_hwid", "spoofed");
        o.description = _("Enter the device model sent with the spoofed HWID.");
        o.editable = true;
        o.rmempty = true;
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "header_authorization", _("Authorization header:"));
        o.description = _("Send custom Authorization header to server with proxy provider request. Leave it empty if you don't need it.");
        o.editable = true;
        o.rmempty = true;
        o.modalonly = true;
        o.validate = function (section_id, value) {
            if (!value || value.trim() === "") {
                return true;
            }
            if (/[\r\n]/.test(value)) {
                return _("Newlines (CR/LF) are not allowed in HTTP headers.");
            }
            return true;
        };

        o = spp.taboption(tabname, form.ListValue, "header_user_agent", _("User agent header:"));
        o.description = _("Choose \"Random\" to pick a browser User-Agent when the configuration is generated. The default is Mihomo.");
        common.defaultUaPresets.forEach(p => o.value(p.value, p.label));
        o.default = providerDefaults.header_user_agent;
        o.rmempty = false;
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "age_private_key", _("AGE private key:"));
        o.description = _("Private key for AGE encryption. Optional.");
        o.password = true;
        o.rmempty = true;
        o.modalonly = true;
        o.validate = function(section_id, value) {
            return common.validateAgePrivateKey(value);
        };

        o = spp.taboption(tabname, form.Value, "header_age_public_key", _("AGE public key:"));
        o.description = _("Public key for AGE encryption. Optional.");
        o.rmempty = true;
        o.modalonly = true;
        o.validate = function(section_id, value) {
            return common.validateAgePublicKey(value);
        };

        tabname = "proxyproviderhelthchk_tab";
        spp.tab(tabname, _("Health check"));

        o = spp.taboption(tabname, form.Flag, "health_check", _("Health check:"));
        o.default = providerDefaults.health_check;
        o.rmempty = false;
        o.description = _("Enable availability checks for nodes from this proxy provider.");
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "health_check_url", _("Check URL:"));
        common.defaultHealthCheckUrls.forEach(item => {
            o.value(item);
        });
        o.default = providerDefaults.health_check_url;
        o.rmempty = false;
        o.validate = function (section_id, value) {
            return (common.isValidHttpUrl(value)) ? true : _("Only http:// or https:// URLs are allowed.");
        };
        o.description = _("URL used to test provider nodes when Health check is enabled.");
        o.retain = true;
        o.depends("health_check", primitives.TRUE);
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "health_check_expected_status", _("Check status:"));
        o.rmempty = false;
        common.defaultHealthCheckResultCode.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = providerDefaults.health_check_expected_status;
        o.retain = true;
        o.depends("health_check", primitives.TRUE);
        o.description = _("HTTP status codes that pass the health check. Enter a code such as 204, a range such as 200-299, or a list such as 204/300-399.");
        o.validate = function (section_id, value) {
            return common.validateHttpStatus(value);
        };
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "health_check_interval", _("Check interval:"));
        o.datatype = datatypes.UINTEGER;
        common.defaultProxyProviderHealthCheckSec.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = providerDefaults.health_check_interval;
        o.retain = true;
        o.depends("health_check", primitives.TRUE);
        o.description = _("Time interval between health checks in seconds. Presets show the equivalent duration in parentheses.");
        o.validate = function (section_id, value) {
            return common.validateSecondsInterval(value);
        };
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "health_check_timeout", _("Check timeout:"));
        o.datatype = datatypes.UINTEGER;
        common.defaultHealthCheckTimeoutMs.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = providerDefaults.health_check_timeout;
        o.retain = true;
        o.depends("health_check", primitives.TRUE);
        o.description = _("Timeout for each individual health check in milliseconds. Presets show the equivalent duration in seconds in parentheses.");
        o.validate = function (section_id, value) {
            return common.validateMillisecondsTimeout(value);
        };
        o.modalonly = true;

        o = spp.taboption(tabname, form.Flag, "health_check_lazy", _("Lazy:"));
        o.default = providerDefaults.health_check_lazy;
        o.rmempty = false;
        o.description = _("Run provider health checks only when needed instead of probing on every interval.");
        o.modalonly = true;

        tabname = "proxyproviderfilter_tab";
        spp.tab(tabname, _("Filters"));

        o = spp.taboption(tabname, form.Value, "filter", _("Filter:"));
        o.description = _("Filter nodes that contain keywords or match regular expressions. Multiple patterns can be separated with | (pipe).");
        o.optional = true;
        o.rmempty = true;
        o.placeholder = _("Example: %s").format("HK|US|(?i)Netflix");
        o.validate = function (section_id, value) {
            return common.isValidKeywordOrRegexList(value);
        };
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "exclude_filter", _("Exclude filter:"));
        o.description = _("Exclude nodes that match keywords or regular expressions. Multiple patterns can be separated with | (pipe).");
        o.optional = true;
        o.rmempty = true;
        o.placeholder = _("Example: %s").format("CN|(?i)douyin");
        o.validate = function (section_id, value) {
            return common.isValidKeywordOrRegexList(value);
        };
        o.modalonly = true;

        o = spp.taboption(tabname, form.Value, "exclude_type", _("Exclude type:"));
        o.description = _("Exclude nodes by proxy type.");
        o.placeholder = _("Example: %s").format("vless|vmess|ss|mieru");
        o.optional = true;
        o.rmempty = true;
        o.validate = function (section_id, value) {
            return common.validateProxyTypeFilter(value);
        };
        o.modalonly = true;

        s = m.section(form.GridSection, "proxies", _("Proxies list:"),
            _("Add individual proxy or direct connections using a URI or a Mihomo outbound JSON object. Assign routing rules to an outbound or add it to a proxy group. Group rules are checked before rules on individual outbounds."));
        s.anonymous = true;
        s.addremove = true;
        s.nodescriptions = true;
        s.cloneable = true;
        s.sortable = true;

        s.handleRemove = handleRoutingRemove;
        s.addModalOptions = handleRoutingModalOptions;

        tabname = "proxiesbasic_tab";
        s.tab(tabname, _("Basic"));

        o = s.taboption(tabname, form.Flag, "enabled", _("Enabled"));
        o.width = "10%";
        o.description = _("Enable or disable this proxy entry without removing it.");
        o.default = proxyDefaults.enabled;
        o.rmempty = false;
        o.editable = true;

        const proxyDetails = new Map();
        const getProxyDetails = (sectionId) => {
            const raw = uci.get(common.binName, sectionId, "proxy_link_object");
            const cached = proxyDetails.get(sectionId);
            if (cached && cached.raw === raw)
                return cached;

            let proxy;
            try {
                const value = JSON.parse(raw || "null");
                proxy = Array.isArray(value) ? value[0] : value;
            } catch { /* malformed entries use the default badges */ }
            const details = {
                raw, type: proxy?.type,
                dialerProxy: proxy?.["dialer-proxy"],
                interfaceName: proxy?.["interface-name"]
            };
            proxyDetails.set(sectionId, details);
            return details;
        };

        o = s.taboption(tabname, form.DummyValue, "_proxy_type", _("Type"));
        o.width = "10%";
        o.modalonly = false;
        o.textvalue = function (section_id) {
            let type;
            if (uci.get(common.binName, section_id, "mode") === "object") {
                type = getProxyDetails(section_id).type;
            } else {
                const uri = uci.get(common.binName, section_id, "proxy_link_uri") || "";
                type = uri.trim().match(/^([a-z][a-z0-9+.-]*):\/\//i)?.[1]?.toLowerCase();
            }
            return typeof type === "string" && type
                ? E("span", { class: "jc-type-badge" }, type.toUpperCase())
                : E("em", {}, _("N/A"));
        };

        o = s.taboption(tabname, form.DummyValue, "_proxy_connection", _("Through:"));
        o.width = "10%";
        o.modalonly = false;
        o.textvalue = function (section_id) {
            let dialerProxy, interfaceName;
            if (uci.get(common.binName, section_id, "mode") === "object") {
                ({ dialerProxy, interfaceName } = getProxyDetails(section_id));
            } else {
                dialerProxy = uci.get(common.binName, section_id, "dialer_proxy");
                interfaceName = uci.get(common.binName, section_id, "interface_name");
            }
            const badges = [];
            for (const [label, value, badgeClass] of [[_("Connect through:"), dialerProxy, "jc-type-badge"], [_("Bind to interface:"), interfaceName, "jc-type-badge jc-interface-badge"]]) {
                if (typeof value === "string" && value.trim())
                    badges.push(E("span", { class: badgeClass, title: label }, value.trim()));
            }
            return badges.length
                ? E("div", { class: "jc-connection-badges" }, badges)
                : E("span", { class: "jc-type-badge jc-default-badge" }, _("Default"));
        };

        o = s.taboption(tabname, form.Value, "name", _("Name:"));
        o.description = _("Proxy name.");
        o.rmempty = false;
        o.cfgvalue = function (section_id) {
            const val = uci.get(common.binName, section_id, "name");
            if (val)
                return val;
            return common.generateRandomName();
        };
        o.validate = function (section_id, value) {
            return common.validateSimpleName(value);
        };

        addRulesSummaryColumn(s, tabname, outboundRulesSpec, rulesetsById, RULES_SUMMARY_WIDTH);

        o = s.taboption(tabname, form.ListValue, "mode", _("Mode:"));
        o.description = _("Choose whether this proxy is defined as a URL or a JSON object.");
        common.defaultProxiesModes.forEach(item => {
            o.value(item.value, item.text);
        });
        o.rmempty = false;
        o.default = proxyDefaults.mode;
        o.modalonly = true;

        o = s.taboption(tabname, form.TextValue, "proxy_link_object", _("JSON object:"));
        o.description = _("JSON object with connection parameters. A single object wrapped in an array is also accepted; the array wrapper is removed when saved.");
        o.rows = JSON_OBJECT_ROWS;
        o.optional = true;
        o.modalonly = true;
        o.depends("mode", "object");
        o.validate = function (section_id, value) {
            return common.validateProxyJsonObject(value);
        };
        o.write = function (section_id, value) {
            return uci.set(common.binName, section_id, "proxy_link_object", common.normalizeProxyJsonObject(value));
        };

        o = s.taboption(tabname, form.Value, "proxy_link_uri", _("Link:"));
        o.description = _("URI link with connection parameters.");
        //o.password = true;
        o.optional = true;
        o.placeholder = _("Example: %s").format("vless://uuid@server:port?type=grpc&security=reality");
        o.validate = function (section_id, value) {
            return (common.isValidProxyLink(value));
        };
        o.depends("mode", "uri");
        o.modalonly = true;

        o = s.taboption(tabname, form.Value, "dialer_proxy", _("Connect through:"));
        o.description = _("Route this proxy through the specified proxy server. Leave empty to use default connection settings.");
        o.optional = true;
        routingOptions.makeDynamic(o, common.binName, [], ["proxies", "proxy_group"], true);
        o.validate = function (section_id, value) {
            if (value === "" || value === undefined || value === null) {
                return true;
            }
            return common.validateSimpleName(value);
        };
        o.depends("mode", "uri");
        o.modalonly = true;

        o = s.taboption(tabname, widgets.DeviceSelect, "interface_name", _("Bind to interface:"));
        o.description = _("Bind this proxy to a specific network device. Leave empty to let the system choose the outgoing interface.");
        o.optional = true;
        o.noaliases = true;
        o.nobridges = true;
        o.noinactive = false;
        o.multiple = false;
        o.filter = common.filterOutboundDeviceSelect;
        o.depends("mode", "uri");
        o.modalonly = true;

        o = s.taboption(tabname, form.ListValue, "ip_version", _("IP version (outbound):"));
        o.description = _("Address resolution strategy for proxy domain names.");
        common.defaultIPVersionValues.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = proxyDefaults.ip_version;
        o.rmempty = false;
        o.depends("mode", "uri");
        o.modalonly = true;

        o = s.taboption(tabname, form.Value, "routing_mark", _("Routing mark:"));
        o.description = _("Optional Linux fwmark applied by Mihomo to outbound connections of this proxy. Leave empty to use the global mark.") + " " +
            _("Example: 0x10000000 (268435456) for zapret2 with FILTER_MARK=0x10000000 enabled.");
        o.optional = true;
        o.rmempty = true;
        o.placeholder = _("Example: %s").format("268435456");
        o.depends("mode", "uri");
        o.validate = function (section_id, value) {
            return common.validateRoutingMark(value);
        };
        o.modalonly = true;

        tabname = "proxieslists_tab";
        s.tab(tabname, _("Rulesets"));

        o = s.taboption(tabname, form.DynamicList, "enabled_list", _("Use with rules:"));
        configureRulesetChoices(o, result.rulesetsItems);
        o.description = _("Predefined rule set lists. Select the ones you want to route through the proxy. Leave this empty if you use proxy groups.");
        o.modalonly = true;

        o = s.taboption(tabname, form.Flag, "use_proxy_for_list_update", _("Get lists through proxy:"));
        o.description = _("If selected, rule set lists will be updated through the proxy.");
        o.rmempty = false;
        o.default = proxyDefaults.use_proxy_for_list_update;
        o.modalonly = true;

        o = s.taboption(tabname, form.Value, "list_update_interval", _("List update interval:"));
        o.description = _("How often remote lists should be checked for updates, in seconds. Presets show the equivalent duration in parentheses.");
        o.datatype = datatypes.UINTEGER;
        common.defaultRuleSetUpdateIntervalSec.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = proxyDefaults.list_update_interval;
        o.rmempty = false;
        o.validate = function (section_id, value) {
            return common.validateListUpdateInterval(value);
        };
        o.modalonly = true;

        o = s.taboption(tabname, form.Value, "size_limit", _("Size limit:"));
        o.description = _("Maximum download size in bytes. Presets show the equivalent size in MiB in parentheses. Use 0 to disable the limit.");
        o.datatype = datatypes.UINTEGER;
        common.defaultDownloadSizeLimits.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = proxyDefaults.size_limit;
        o.rmempty = false;
        o.modalonly = true;

        if (result.geoDataMode) {
            tabname = "proxiesgeodatarules_tab";
            s.tab(tabname, _("Geodata rules"));

            o = s.taboption(tabname, form.DynamicList, "enabled_geosite_list", _("Use with geosite:"));
            o.description = _("Select geosite lists whose matching domains should be routed through this proxy. Leave this empty when those lists are handled by proxy groups.");
            o.modalonly = true;
            o.optional = true;
            o.editable = true;

            o = s.taboption(tabname, form.DynamicList, "enabled_geoip_list", _("Use with geoip:"));
            o.description = _("Select GeoIP lists whose matching networks should be routed through this proxy. Leave this empty when those lists are handled by proxy groups.");
            o.modalonly = true;
            o.optional = true;
            o.editable = true;
        }

        tabname = "proxiesmanualrules_tab";
        s.tab(tabname, _("Manual rules"));

        o = s.taboption(tabname, DomainSuffixList, "additional_domain_route", _("Domain suffix:"));
        o.description = _("Traffic to domains matching this suffix will go through this proxy (example: google.com).") + " " + _("Enter one suffix per line.");
        o.optional = true;
        o.placeholder = _("Example: %s").format("domain.tld");
        o.modalonly = true;

        o = s.taboption(tabname, CidrList, "additional_destip_route", _("IP CIDR:"));
        o.description = _("Traffic to this destination IP address or subnet will go through this proxy.") + " " + _("Enter one CIDR per line.");
        o.placeholder = _("Example: %s").format("203.0.113.0/24");
        o.optional = true;
        o.modalonly = true;

        o = s.taboption(tabname, CidrList, "additional_srcip_route", _("Source IP CIDR:"));
        o.description = _("Traffic from this local IP address or subnet will go through this proxy.") + " " + _("Enter one CIDR per line.");
        o.placeholder = _("Example: %s").format("192.0.2.10/32");
        o.optional = true;
        o.editable = true;
        o.modalonly = true;

        o = s.taboption(tabname, DestinationPortList, "additional_udp_dst_port_route", _("UDP destination ports:"));
        o.description = _("Enter one destination port or range per line (0-65535), e.g. 443 or 10000-20000. This matches traffic already received by Mihomo.");
        o.placeholder = _("Example: %s").format("443\n10000-20000");
        o.optional = true;
        o.modalonly = true;

        o = s.taboption(tabname, DestinationPortList, "additional_tcp_dst_port_route", _("TCP destination ports:"));
        o.description = _("Enter one destination port or range per line (0-65535), e.g. 443 or 10000-20000. This matches traffic already received by Mihomo.");
        o.placeholder = _("Example: %s").format("443\n10000-20000");
        o.optional = true;
        o.modalonly = true;

        s2 = m.section(form.GridSection, "proxy_group", _("Proxy groups:"),
            _("Use a group to route through individual proxies, subscription nodes, or both. Choose Select to pick a node manually, Fallback to use the first healthy node, Load balancer to distribute connections, or URL Test to select by measured latency. Subscription nodes use their provider's check interval when its health check is enabled."));
        s2.anonymous = true;
        s2.addremove = true;
        s2.nodescriptions = true;
        s2.cloneable = true;
        s2.sortable = true;
        s2.handleRemove = handleRoutingRemove;
        s2.addModalOptions = handleRoutingModalOptions;

        tabname = "proxygroupsbasic_tab";
        s2.tab(tabname, _("Basic"));

        o = s2.taboption(tabname, form.Flag, "enabled", _("Enabled"));
        o.width = "10%";
        o.description = _("Enable or disable this proxy group without removing it.");
        o.default = groupDefaults.enabled;
        o.rmempty = false;
        o.editable = true;

        o = s2.taboption(tabname, form.ListValue, "group_type", _("Group type:"));
        o.width = "10%";
        common.defaultProxyGroupsTypes.forEach(item => {
            o.value(item.value, item.text);
        });
        o.rmempty = false;
        o.default = groupDefaults.group_type;
        o.description = _("Choose how this group selects a proxy, such as select, fallback, load balancing, or URL test.");
        o.textvalue = function (section_id) {
            const type = this.cfgvalue(section_id) || this.default;
            const label = common.defaultProxyGroupsTypes.find(item => item.value === type)?.text || type;
            return E("span", { class: "jc-type-badge" }, label.toUpperCase());
        };

        o = s2.taboption(tabname, form.Value, "name", _("Name:"));
        o.description = _("Proxy group name.");
        o.rmempty = false;
        o.cfgvalue = function (section_id) {
            const val = uci.get(common.binName, section_id, "name");
            if (val)
                return val;
            return common.generateRandomName();
        };
        o.validate = function (section_id, value) {
            return common.validateSimpleName(value);
        };

        addRulesSummaryColumn(s2, tabname, outboundRulesSpec, rulesetsById, RULES_SUMMARY_WIDTH);

        o = s2.taboption(tabname, form.ListValue, "strategy", _("Group strategy:"));
        common.defaultProxyGroupsBalanceModeStrategies.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = common.defaultProxyGroupsBalanceModeStrategies[0].value;
        o.depends("group_type", "load-balance");
        o.depends("group_type", "load-balancer");
        o.description = _("Choose how the load-balance group distributes traffic across available proxies.");
        o.modalonly = true;

        o = s2.taboption(tabname, form.DynamicList, "proxies", _("Proxies:"));
        o.description = _("List proxy entries that belong to this group.");
        o.placeholder = _("Example: %s").format("proxy-name");
        o.optional = true;
        o.editable = true;
        o.validate = function (section_id, value) {
            if (!value || value.trim() === "") return true;
            return common.validateSimpleName(value);
        };
        o.modalonly = true;
        routingOptions.makeDynamic(o, common.binName, [], ["proxies", "proxy_group"], true);

        o = s2.taboption(tabname, form.DynamicList, "providers", _("Providers:"));
        o.description = _("List proxy providers whose nodes should be included in this group.");
        o.placeholder = _("Example: %s").format("provider-name");
        o.optional = true;
        o.editable = true;
        o.validate = function (section_id, value) {
            if (!value || value.trim() === "") return true;
            return common.validateSimpleName(value);
        };
        o.modalonly = true;
        routingOptions.makeDynamic(o, common.binName, [], ["proxy_provider"]);

        tabname = "proxygrouphelthchk_tab";
        s2.tab(tabname, _("Health check"));

        o = s2.taboption(tabname, form.Value, "max_failed_times", _("Max failed times:"));
        o.datatype = datatypes.UINTEGER;
        o.rmempty = false;
        common.defaultMaxFailedTimes.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = groupDefaults.max_failed_times;
        o.description = _("Number of connection failures within the check timeout window that triggers an immediate group health check.");
        o.validate = function (section_id, value) {
            return common.validateIntegerRange(value, 1, 100);
        };
        o.modalonly = true;

        o = s2.taboption(tabname, form.Value, "check_url", _("Check URL:"));
        common.defaultHealthCheckUrls.forEach(item => {
            o.value(item);
        });
        o.default = groupDefaults.check_url;
        o.rmempty = false;
        o.validate = function (section_id, value) {
            return (common.isValidHttpUrl(value)) ? true : _("Only http:// or https:// URLs are allowed.");
        };
        o.description = _("URL used to test nodes listed directly in the group. Nodes imported from a provider use that provider's health check settings.");
        o.modalonly = true;

        o = s2.taboption(tabname, form.Value, "expected_status", _("Check status:"));
        common.defaultHealthCheckResultCode.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = groupDefaults.expected_status;
        o.rmempty = false;
        o.description = _("HTTP status codes that pass the health check. Enter a code such as 204, a range such as 200-299, or a list such as 204/300-399.");
        o.validate = function (section_id, value) {
            return common.validateHttpStatus(value);
        };
        o.modalonly = true;

        o = s2.taboption(tabname, form.Value, "check_interval", _("Check interval:"));
        o.datatype = datatypes.UINTEGER;
        common.defaultProxyGroupIntervalSec.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = groupDefaults.check_interval;
        o.rmempty = false;
        o.description = _("Time interval between health checks in seconds. Presets show the equivalent duration in parentheses.");
        o.validate = function (section_id, value) {
            return common.validateSecondsInterval(value);
        };
        o.modalonly = true;

        o = s2.taboption(tabname, form.Value, "tolerance", _("Tolerance:"));
        o.datatype = datatypes.UINTEGER;
        common.defaultUrlTestToleranceMs.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = common.defaultUrlTestToleranceMs[4].value;
        o.rmempty = false;
        o.description = _("Proxies switch tolerance, measured in milliseconds (ms).");
        o.depends("group_type", "url-test");
        o.validate = function (section_id, value) {
            return common.validateIntegerRange(value, 0, 10000);
        };
        o.modalonly = true;

        o = s2.taboption(tabname, form.Value, "default_selected", _("Default selected:"));
        o.description = _("Name of the proxy/group that should be selected by default.");
        o.depends("group_type", "select");
        o.rmempty = true;
        o.modalonly = true;

        o = s2.taboption(tabname, form.Value, "check_timeout", _("Check timeout:"));
        o.datatype = datatypes.UINTEGER;
        o.rmempty = false;
        common.defaultHealthCheckTimeoutMs.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = groupDefaults.check_timeout;
        o.description = _("Timeout in milliseconds for each group health check. It also sets the time window for counting connection failures.");
        o.validate = function (section_id, value) {
            return common.validateMillisecondsTimeout(value);
        };
        o.modalonly = true;

        o = s2.taboption(tabname, form.Flag, "lazy", _("Lazy:"));
        o.default = groupDefaults.lazy;
        o.rmempty = false;
        o.description = _("Run group health checks only when needed instead of probing on every interval.");
        o.modalonly = true;

        tabname = "proxiesgroupfilter_tab";
        s2.tab(tabname, _("Filters"));

        o = s2.taboption(tabname, form.Value, "filter", _("Filter:"));
        o.description = _("Filter nodes that contain keywords or match regular expressions. Multiple patterns can be separated with | (pipe).");
        o.optional = true;
        o.rmempty = true;
        o.placeholder = _("Example: %s").format("HK|US|(?i)Netflix");
        o.validate = function (section_id, value) {
            return common.isValidKeywordOrRegexList(value);
        };
        o.modalonly = true;

        o = s2.taboption(tabname, form.Value, "exclude_filter", _("Exclude filter:"));
        o.description = _("Exclude nodes that match keywords or regular expressions. Multiple patterns can be separated with | (pipe).");
        o.optional = true;
        o.rmempty = true;
        o.placeholder = _("Example: %s").format("CN|(?i)douyin");
        o.validate = function (section_id, value) {
            return common.isValidKeywordOrRegexList(value);
        };
        o.modalonly = true;

        o = s2.taboption(tabname, form.Value, "exclude_type", _("Exclude type:"));
        o.description = _("Exclude nodes by proxy type.");
        o.placeholder = _("Example: %s").format("vless|vmess|ss|mieru");
        o.optional = true;
        o.rmempty = true;
        o.validate = function (section_id, value) {
            return common.validateProxyTypeFilter(value);
        };
        o.modalonly = true;

        tabname = "proxiesgrouplist_tab";
        s2.tab(tabname, _("Rulesets"));

        o = s2.taboption(tabname, form.DynamicList, "enabled_list", _("Use with rules:"));
        configureRulesetChoices(o, result.rulesetsItems);
        o.description = _("Predefined rule set lists. Select the ones you want to route through the proxy group.");
        o.modalonly = true;

        o = s2.taboption(tabname, form.Flag, "use_proxy_group_for_list_update", _("Get lists through proxy group:"));
        o.description = _("If selected, rule set lists will be updated through the proxy group.");
        o.rmempty = false;
        o.default = groupDefaults.use_proxy_group_for_list_update;
        o.modalonly = true;

        o = s2.taboption(tabname, form.Value, "list_update_interval", _("List update interval:"));
        o.description = _("How often remote lists should be checked for updates, in seconds. Presets show the equivalent duration in parentheses.");
        o.datatype = datatypes.UINTEGER;
        common.defaultRuleSetUpdateIntervalSec.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = groupDefaults.list_update_interval;
        o.rmempty = false;
        o.validate = function (section_id, value) {
            return common.validateListUpdateInterval(value);
        };
        o.modalonly = true;

        o = s2.taboption(tabname, form.Value, "size_limit", _("Size limit:"));
        o.description = _("Maximum download size in bytes. Presets show the equivalent size in MiB in parentheses. Use 0 to disable the limit.");
        o.datatype = datatypes.UINTEGER;
        common.defaultDownloadSizeLimits.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = groupDefaults.size_limit;
        o.rmempty = false;
        o.modalonly = true;

        if (result.geoDataMode) {
            tabname = "proxiesgroupgeodatarules_tab";
            s2.tab(tabname, _("Geodata rules"));

            o = s2.taboption(tabname, form.DynamicList, "enabled_geosite_list", _("Use with geosite:"));
            o.description = _("Select geosite lists whose matching domains should be routed through this proxy group.");
            o.modalonly = true;
            o.optional = true;
            o.editable = true;

            o = s2.taboption(tabname, form.DynamicList, "enabled_geoip_list", _("Use with geoip:"));
            o.description = _("Select GeoIP lists whose matching networks should be routed through this proxy group.");
            o.modalonly = true;
            o.optional = true;
            o.editable = true;
        }

        tabname = "proxiesgroupmanualrules_tab";
        s2.tab(tabname, _("Manual rules"));

        o = s2.taboption(tabname, DomainSuffixList, "additional_domain_route", _("Domain suffix:"));
        o.description = _("Traffic to domains matching this suffix will go through the selected proxy group (example: google.com).") + " " + _("Enter one suffix per line.");
        o.optional = true;
        o.placeholder = _("Example: %s").format("domain.tld");
        o.editable = true;
        o.modalonly = true;

        o = s2.taboption(tabname, CidrList, "additional_destip_route", _("IP CIDR:"));
        o.description = _("Traffic to this destination IP address or subnet will go through the selected proxy group.") + " " + _("Enter one CIDR per line.");
        o.placeholder = _("Example: %s").format("203.0.113.0/24");
        o.optional = true;
        o.editable = true;
        o.modalonly = true;

        o = s2.taboption(tabname, CidrList, "additional_srcip_route", _("Source IP CIDR:"));
        o.description = _("Traffic from this local IP address or subnet will go through the selected proxy group.") + " " + _("Enter one CIDR per line.");
        o.placeholder = _("Example: %s").format("192.0.2.10/32");
        o.optional = true;
        o.editable = true;
        o.modalonly = true;

        o = s2.taboption(tabname, DestinationPortList, "additional_udp_dst_port_route", _("UDP destination ports:"));
        o.description = _("Enter one destination port or range per line (0-65535), e.g. 443 or 10000-20000. This matches traffic already received by Mihomo.");
        o.placeholder = _("Example: %s").format("443\n10000-20000");
        o.optional = true;
        o.modalonly = true;

        o = s2.taboption(tabname, DestinationPortList, "additional_tcp_dst_port_route", _("TCP destination ports:"));
        o.description = _("Enter one destination port or range per line (0-65535), e.g. 443 or 10000-20000. This matches traffic already received by Mihomo.");
        o.placeholder = _("Example: %s").format("443\n10000-20000");
        o.optional = true;
        o.modalonly = true;

        s4 = m.section(form.GridSection, "block_rules", _("Block overrides:"),
            _("Block domains and destination IP ranges using rulesets or manual entries. Mihomo DNS handles domain blocking. IP blocks are checked after fixed inbound routes and before direct, group, and proxy rules."));
        s4.anonymous = true;
        s4.addremove = false;
        s4.nodescriptions = true;
        s4.filter = function (section_id) {
            return section_id === "block_rules";
        };

        tabname = "rejectrules_tab";
        s4.tab(tabname, _("Rulesets"));

        o = s4.taboption(tabname, form.Flag, "enabled", _("Enabled"));
        o.width = "10%";
        o.description = _("Enable or disable block rules.");
        o.default = primitives.TRUE;
        o.rmempty = false;
        o.editable = true;

        o = s4.taboption(tabname, form.DynamicList, "enabled_blocklist", _("Use with rules:"));
        configureRulesetChoices(o, result.blockRulesetsItems);
        o.description = _("Ready-made blocklists for ads and harmful sites. Matching traffic will be blocked. Choose the ones you want to use, or leave this empty.");
        o.modalonly = true;

        o = s4.taboption(tabname, form.DummyValue, "_download_proxy", _("Download through:"));
        o.modalonly = false;
        o.textvalue = function (sectionId) {
            const proxy = uci.get(common.binName, sectionId, "proxy") || common.endRuleOptions[0].value;
            const label = common.endRuleOptions.find(item => item.value === proxy)?.text || proxy;
            return E("div", { class: "jc-connection-badges" }, [
                E("span", { class: "jc-type-badge" }, label)
            ]);
        };

        addRulesSummaryColumn(s4, tabname, {
            title: stripTrailingColon(_("Block overrides:")),
            rulesets: "enabled_blocklist",
            geosite: "enabled_geosite_blocklist",
            geoip: "enabled_geoip_blocklist",
            domains: "additional_domain_blockroute",
            destIP: "additional_destip_blockroute"
        }, blockRulesetsById, RULES_SUMMARY_WIDTH);

        o = s4.taboption(tabname, form.ListValue, "proxy", _("Download through:"));
        o.description = _("Choose which proxy or group should be used when downloading these lists from the internet.");
        o.value(common.endRuleOptions[0].value, common.endRuleOptions[0].text);
        o.default = common.endRuleOptions[0].value;
        o.rmempty = false;
        o.modalonly = true;
        routingOptions.makeDynamic(o, common.binName, [common.endRuleOptions[0]]);

        o = s4.taboption(tabname, form.Value, "list_update_interval", _("List update interval:"));
        o.description = _("How often remote lists should be checked for updates, in seconds. Presets show the equivalent duration in parentheses.");
        o.datatype = datatypes.UINTEGER;
        o.rmempty = false;
        common.defaultRuleSetUpdateIntervalSec.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = common.defaultRuleSetUpdateIntervalSec[2].value;
        o.validate = function (section_id, value) {
            return common.validateListUpdateInterval(value);
        };
        o.modalonly = true;

        o = s4.taboption(tabname, form.Value, "size_limit", _("Size limit:"));
        o.description = _("Maximum download size in bytes. Presets show the equivalent size in MiB in parentheses. Use 0 to disable the limit.");
        o.datatype = datatypes.UINTEGER;
        common.defaultDownloadSizeLimits.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = common.defaultDownloadSizeLimits[5].value;
        o.rmempty = false;
        o.modalonly = true;

        if (result.geoDataMode) {
            tabname = "rejectgeodatarules_tab";
            s4.tab(tabname, _("Geodata rules"));

            o = s4.taboption(tabname, form.DynamicList, "enabled_geosite_blocklist", _("Use with geosite:"));
            o.description = _("Select geosite lists whose matching domains should be blocked.");
            o.modalonly = true;
            o.optional = true;
            o.editable = true;

            o = s4.taboption(tabname, form.DynamicList, "enabled_geoip_blocklist", _("Use with geoip:"));
            o.description = _("Select GeoIP lists whose matching networks should be blocked.");
            o.modalonly = true;
            o.optional = true;
            o.editable = true;
        }

        tabname = "rejectmanualrules_tab";
        s4.tab(tabname, _("Manual rules"));

        o = s4.taboption(tabname, DomainSuffixList, "additional_domain_blockroute", _("Domain suffix:"));
        o.description = _("Traffic to domains matching this suffix will be blocked (example: google.com).") + " " + _("Enter one suffix per line.");
        o.optional = true;
        o.placeholder = _("Example: %s").format("domain.tld");
        o.editable = true;
        o.modalonly = true;

        o = s4.taboption(tabname, form.DynamicList, "additional_destip_blockroute", _("IPv4 CIDR:"));
        o.description = _("Traffic to this IPv4 address or subnet will be blocked (example: 1.1.1.1/32).");
        o.placeholder = _("Example: %s").format("8.8.8.8/32");
        o.optional = true;
        o.editable = true;
        o.datatype = datatypes.CIDR4;
        o.modalonly = true;

        const direct = m.section(form.GridSection, "direct_rules", _("Direct overrides:"),
            _("Send matching traffic through Mihomo's DIRECT action. These rules are checked after blocking and before group and proxy rules."));
        direct.anonymous = true;
        direct.addremove = false;
        direct.nodescriptions = true;
        direct.filter = sectionId => sectionId === "direct_rules";

        tabname = "directrules_tab";
        direct.tab(tabname, _("Rulesets"));

        o = direct.taboption(tabname, form.Flag, "enabled", _("Enabled"));
        o.width = "10%";
        o.default = primitives.TRUE;
        o.rmempty = false;
        o.editable = true;

        o = direct.taboption(tabname, form.DynamicList, "enabled_list", _("Use with rules:"));
        configureRulesetChoices(o, result.rulesetsItems);
        o.modalonly = true;

        o = direct.taboption(tabname, form.DummyValue, "_download_proxy", _("Download through:"));
        o.modalonly = false;
        o.textvalue = function (sectionId) {
            const proxy = uci.get(common.binName, sectionId, "proxy") || common.endRuleOptions[0].value;
            const label = common.endRuleOptions.find(item => item.value === proxy)?.text || proxy;
            return E("div", { class: "jc-connection-badges" }, [
                E("span", { class: "jc-type-badge" }, label)
            ]);
        };

        addRulesSummaryColumn(direct, tabname, {
            title: stripTrailingColon(_("Direct overrides:")),
            rulesets: "enabled_list",
            geosite: "enabled_geosite_list",
            geoip: "enabled_geoip_list",
            domains: "additional_domain_direct",
            destIP: "additional_destip_direct"
        }, rulesetsById, RULES_SUMMARY_WIDTH);

        o = direct.taboption(tabname, form.ListValue, "proxy", _("Download through:"));
        o.description = _("Choose which proxy or group should be used when downloading these lists from the internet.");
        o.value(common.endRuleOptions[0].value, common.endRuleOptions[0].text);
        o.default = common.endRuleOptions[0].value;
        o.rmempty = false;
        o.modalonly = true;
        routingOptions.makeDynamic(o, common.binName, [common.endRuleOptions[0]]);

        o = direct.taboption(tabname, form.Value, "list_update_interval", _("List update interval:"));
        o.description = _("How often remote lists should be checked for updates, in seconds. Presets show the equivalent duration in parentheses.");
        o.datatype = datatypes.UINTEGER;
        o.rmempty = false;
        common.defaultRuleSetUpdateIntervalSec.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = common.defaultRuleSetUpdateIntervalSec[2].value;
        o.validate = (sectionId, value) => common.validateListUpdateInterval(value);
        o.modalonly = true;

        o = direct.taboption(tabname, form.Value, "size_limit", _("Size limit:"));
        o.description = _("Maximum download size in bytes. Presets show the equivalent size in MiB in parentheses. Use 0 to disable the limit.");
        o.datatype = datatypes.UINTEGER;
        o.rmempty = false;
        common.defaultDownloadSizeLimits.forEach(item => {
            o.value(item.value, item.text);
        });
        o.default = common.defaultDownloadSizeLimits[5].value;
        o.modalonly = true;

        if (result.geoDataMode) {
            tabname = "directgeodatarules_tab";
            direct.tab(tabname, _("Geodata rules"));

            o = direct.taboption(tabname, form.DynamicList, "enabled_geosite_list", _("Use with geosite:"));
            o.optional = true;
            o.editable = true;
            o.modalonly = true;

            o = direct.taboption(tabname, form.DynamicList, "enabled_geoip_list", _("Use with geoip:"));
            o.optional = true;
            o.editable = true;
            o.modalonly = true;
        }

        tabname = "directmanualrules_tab";
        direct.tab(tabname, _("Manual rules"));

        o = direct.taboption(tabname, DomainSuffixList, "additional_domain_direct", _("Domain suffix:"));
        o.optional = true;
        o.modalonly = true;

        o = direct.taboption(tabname, CidrList, "additional_destip_direct", _("IP CIDR:"));
        o.description = _("Enter one CIDR per line.");
        o.optional = true;
        o.modalonly = true;

        //            .cbi-section:not(:nth-last-of-type(-n+2)) > .cbi-section-node { max-height:395px; min-height:395px; overflow-y:auto; }
        //
        //@media (max-width: 768px) {
        //    .cbi-section:not(:nth-last-of-type(-n+2)) > .cbi-section-node { max-height:none; min-height:0; overflow-y:visible; }
        //}
        //.cbi-section-create { width:100% !important; padding:10px 0 !important; }
        //.cbi-section { border:0 !important; border-bottom:1px solid #595959 !important; }
        let formContainer;
        const syncActionsColumnWidth = (attemptsLeft) => {
            if (!formContainer)
                return;
            if (!document.body.contains(formContainer)) {
                if (attemptsLeft > 0)
                    requestAnimationFrame(() => syncActionsColumnWidth(attemptsLeft - 1));
                return;
            }
            const refs = formContainer.querySelectorAll(
                "#cbi-justclash-proxy_provider td.cbi-section-actions, #cbi-justclash-proxies td.cbi-section-actions, #cbi-justclash-proxy_group td.cbi-section-actions"
            );
            let maxWidth = 0;
            refs.forEach((cell) => {
                const width = Math.ceil(cell.getBoundingClientRect().width);
                if (width > maxWidth)
                    maxWidth = width;
            });
            if (maxWidth > 0)
                formContainer.style.setProperty("--jc-actions-width", `${maxWidth}px`);
            else
                formContainer.style.removeProperty("--jc-actions-width");
        };

        const toolbar = proxyBulkImport.create({
            map: m,
            configName: common.binName,
            providerDefaults: Object.fromEntries(spp.children
                .filter(option => typeof option.default === "string")
                .map(option => [option.option, option.default])),
            notificationTimeout: common.notificationTimeout,
            replaceForm: (nextForm) => {
                formContainer.replaceChildren(nextForm);
                requestAnimationFrame(() => syncActionsColumnWidth(5));
            }
        });

        const style = E("style", {}, `
            ul.dropdown { max-height:320px !important; }
            .jc-routing-form .jc-type-badge {
                display: inline-block;
                padding: 0.1rem 0.55rem;
                border-radius: 0.25rem;
                line-height: 1.5;
                white-space: nowrap;
                color: var(--jc-badge-color, var(--primary-color-medium, #4f8cff));
                border: 1px solid color-mix(in srgb, var(--jc-badge-color, var(--primary-color-medium, #4f8cff)) 25%, transparent);
                background: color-mix(in srgb, var(--jc-badge-color, var(--primary-color-medium, #4f8cff)) 10%, transparent);
            }
            .jc-routing-form .jc-default-badge {
                --jc-badge-color: var(--warn-color-medium, #fd7e14);
            }
            .jc-routing-form .jc-interface-badge {
                --jc-badge-color: var(--success-color-medium, #2f9e44);
            }
            .jc-routing-form .jc-connection-badges {
                display: flex;
                flex-wrap: wrap;
                gap: 0.25rem;
            }
            .jc-routing-form .jc-connection-badges .jc-type-badge {
                white-space: normal;
                overflow-wrap: anywhere;
            }
            .jc-routing-form .jc-rules-ip-badge {
                --jc-badge-color: var(--text-color-medium, #6b7280);
            }
            .jc-routing-form .jc-rules-port-badge {
                --jc-badge-color: var(--error-color-medium, #d9480f);
            }
            .jc-routing-form .jc-rules-empty {
                color: var(--text-color-medium, #6b7280);
            }
            .jc-routing-form .jc-rules-summary-btn {
                display: inline-flex;
                flex-wrap: wrap;
                gap: 0.25rem;
                padding: 0;
                border: 0;
                background: transparent;
                font: inherit;
                text-align: left;
                cursor: pointer;
            }
            .jc-routing-form .jc-rules-summary-btn:hover .jc-type-badge,
            .jc-routing-form .jc-rules-summary-btn:focus-visible .jc-type-badge {
                background: color-mix(in srgb, var(--jc-badge-color, var(--primary-color-medium, #4f8cff)) 20%, transparent);
                border-color: color-mix(in srgb, var(--jc-badge-color, var(--primary-color-medium, #4f8cff)) 45%, transparent);
            }
            .jc-routing-form .jc-rules-summary-btn:focus-visible {
                outline: 2px solid var(--primary-color-medium, #4f8cff);
                outline-offset: 2px;
                border-radius: 0.25rem;
            }
            .jc-rules-modal-body {
                display: flex;
                flex-direction: column;
                gap: 0.75rem;
                max-height: 60vh;
                overflow-y: auto;
                margin-bottom: 1rem;
            }
            .jc-rules-modal-heading {
                margin-bottom: 0.35rem;
            }
            .jc-rules-modal-count {
                color: var(--text-color-medium, #6b7280);
            }
            .jc-rules-modal-list {
                list-style: none;
                margin: 0;
                padding: 0;
                display: flex;
                flex-direction: column;
                gap: 0.25rem;
            }
            .jc-rules-modal-ruleset {
                display: flex;
                flex-wrap: wrap;
                align-items: center;
                gap: 0.35rem;
                padding: 0.25rem 0.45rem;
                border: 1px solid var(--border-color-medium, rgba(127, 127, 127, 0.25));
                border-radius: 0.25rem;
                background: var(--background-color-high, transparent);
            }
            .jc-rules-modal-name {
                font-weight: 500;
            }
            .jc-rules-modal-chips {
                display: flex;
                flex-wrap: wrap;
                gap: 0.25rem;
            }
            .jc-rules-chip {
                padding: 0.1rem 0.4rem;
                border-radius: 0.25rem;
                border: 1px solid var(--border-color-medium, rgba(127, 127, 127, 0.25));
                background: var(--background-color-medium, rgba(127, 127, 127, 0.08));
                overflow-wrap: anywhere;
            }
            .jc-rules-modal-badge {
                display: inline-block;
                margin-left: auto;
                padding: 0.05rem 0.45rem;
                border-radius: 0.25rem;
                font-size: 0.85em;
                color: var(--primary-color-medium, #4f8cff);
                border: 1px solid color-mix(in srgb, var(--primary-color-medium, #4f8cff) 25%, transparent);
                background: color-mix(in srgb, var(--primary-color-medium, #4f8cff) 10%, transparent);
            }
            .jc-rules-modal-badge-warn {
                color: var(--warn-color-medium, #fd7e14);
                border-color: color-mix(in srgb, var(--warn-color-medium, #fd7e14) 25%, transparent);
                background: color-mix(in srgb, var(--warn-color-medium, #fd7e14) 10%, transparent);
            }
            #cbi-justclash-block_rules > .cbi-section-actions > div,
            #cbi-justclash-direct_rules > .cbi-section-actions > div {
                display: inline-flex;
            }
            @media (min-width: 769px) {
                .jc-routing-form #cbi-justclash-block_rules .cbi-section-actions,
                .jc-routing-form #cbi-justclash-direct_rules .cbi-section-actions {
                    min-width: var(--jc-actions-width, auto) !important;
                    width: var(--jc-actions-width, auto) !important;
                    box-sizing: border-box;
                }
            }
            .cbi-value[data-name="enabled"] .cbi-value-title,
            .cbi-value[data-name="proxy_link_uri"] .cbi-value-title,
            .cbi-value[data-name="subscription"] .cbi-value-title,
            .cbi-value[data-name="group_type"] .cbi-value-title,
            .cbi-value[data-name="enabled_list"] .cbi-value-title,
            .cbi-value[data-name="enabled_blocklist"] .cbi-value-title,
            .cbi-value[data-name="use_proxy_for_list_update"] .cbi-value-title,
            .cbi-value[data-name="additional_domain_route"] .cbi-value-title,
            .cbi-value[data-name="additional_domain_blockroute"] .cbi-value-title,
            .cbi-value[data-name="health_check"] .cbi-value-title,
            .cbi-value[data-name="filter"] .cbi-value-title {
                color: var(--error-color-medium, #f44336) !important;
            }
        `);
        return m.render().then((formEl) => {
            formContainer = E("div", { class: "jc-routing-form" }, [formEl]);
            requestAnimationFrame(() => syncActionsColumnWidth(5));
            return E("div", {}, [style, toolbar, formContainer]);
        });
    }
});

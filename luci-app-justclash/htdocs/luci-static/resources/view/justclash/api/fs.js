"use strict";
"require baseclass";
"require fs";
"require view.justclash.common as common";
"require view.justclash.lib.rulesets as rulesetsCodec";

return baseclass.extend({
    async readFileSafe(path, fallback = "") {
        try {
            const content = await fs.read_direct(path);
            return content ?? fallback;
        } catch {
            return fallback;
        }
    },

    async saveFileSafe(routingContent, blockingContent) {
        // Empty files are valid too, despite what older rpcd thinks.
        const routingBackup = await fs.read_direct(common.userRulesetsFilePath) ?? "[]\n";
        const blockingBackup = await fs.read_direct(common.userBlockRulesetsFilePath) ?? "[]\n";

        try {
            await fs.write(common.userRulesetsFilePath, routingContent ?? "[]\n");
            await fs.write(common.userBlockRulesetsFilePath, blockingContent ?? "[]\n");
        } catch {
            let rollbackFailed = false;

            try {
                await fs.write(common.userRulesetsFilePath, routingBackup);
            } catch {
                rollbackFailed = true;
            }

            try {
                await fs.write(common.userBlockRulesetsFilePath, blockingBackup);
            } catch {
                rollbackFailed = true;
            }

            throw new Error(rollbackFailed
                ? _("Failed to save rulesets and rollback was incomplete.")
                : _("Failed to save rulesets; previous content was restored."));
        }
    },

    parseNameYamlEntries(content) {
        return rulesetsCodec.parse(content).map(rule => ({
            name: rule.name,
            yamlName: rule.id,
            type: rule.type
        }));
    },

    async readNameYamlEntries(path) {
        const content = await this.readFileSafe(path);
        return this.parseNameYamlEntries(content);
    }
});

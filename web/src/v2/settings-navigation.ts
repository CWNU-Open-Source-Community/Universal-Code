// Stable fragment names also link from the composer, task details and history.
export const settingsSections = [
  "general", "appearance", "shortcuts", "usage", "about", "archived",
  "connections", "models", "configuration", "extensions", "skills", "environment",
  "task-configuration", "permissions",
  "advanced-models", "model-diagnostics", "model-pricing", "records", "terminal", "verification", "mcp", "lsp", "plugins",
  "browser", "services", "execution", "task-web",
] as const;
export type V2SettingsSection = typeof settingsSections[number] | "keyboard";

const parentSection: Partial<Record<V2SettingsSection, V2SettingsSection>> = {
  "advanced-models": "models", "model-pricing": "models", "model-diagnostics": "models",
  keyboard: "shortcuts", records: "appearance",
  terminal: "environment", verification: "environment",
  mcp: "extensions", lsp: "extensions", plugins: "extensions",
  browser: "permissions", services: "permissions", execution: "permissions", "task-web": "permissions",
};

export function settingsCategory(section: V2SettingsSection) {
  return parentSection[section] ?? section;
}

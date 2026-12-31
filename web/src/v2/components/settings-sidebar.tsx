import { useLayoutEffect, useRef, useState } from "react";
import {
  Activity, ArchiveRestore, ArrowLeft, Blocks, Box, ChartNoAxesCombined, CodeXml, Cpu, Globe, History,
  Info, Keyboard, ListChecks, Monitor, PackageSearch, Palette, PlugZap, Puzzle, Search, Server,
  Settings, ShieldCheck, SlidersHorizontal, Tags, Terminal, Waypoints, type LucideIcon,
} from "lucide-react";
import { useLocale } from "../../lib/locale";
import { settingsCategory, type V2SettingsSection } from "../settings-navigation";

interface Entry {
  id: V2SettingsSection;
  label: [string, string];
  icon: LucideIcon;
  keywords?: string;
  searchOnly?: boolean;
}

const groups: { label: [string, string]; items: Entry[] }[] = [
  { label: ["应用", "Application"], items: [
    { id: "general", label: ["常规", "General"], icon: Settings, keywords: "语言 通知 发送 消息 目录 本地聊天 language notification enter send directory folder" },
    { id: "appearance", label: ["外观", "Appearance"], icon: Palette, keywords: "主题 字体 字号 雾透 速写本 颜色 配色 浅色 深色 theme font size color mist light dark sketchbook" },
    { id: "records", label: ["记录显示", "Record preferences"], icon: History, searchOnly: true, keywords: "历史记录 间距 导航 history density run navigation" },
    { id: "shortcuts", label: ["快捷键", "Shortcuts"], icon: Keyboard, keywords: "键盘 keyboard hotkeys bindings" },
    { id: "usage", label: ["用量统计", "Usage"], icon: ChartNoAxesCombined, keywords: "费用 消耗 趋势 缓存 token cost cache" },
  ] },
  { label: ["模型与工具", "Models and tools"], items: [
    { id: "models", label: ["模型", "Models"], icon: Cpu, keywords: "供应商 密钥 账号 provider api key openai deepseek claude chatgpt codex" },
    { id: "model-pricing", label: ["模型价格", "Model pricing"], icon: Tags, searchOnly: true, keywords: "定价 计价 价格快照 price rates" },
    { id: "model-diagnostics", label: ["模型诊断", "Model diagnostics"], icon: Activity, searchOnly: true, keywords: "模型检查 model check" },
    { id: "configuration", label: ["网页访问", "Web access"], icon: Globe, keywords: "网络 联网 搜索 域名 允许列表 网站 网络配置 搜索来源 原生搜索 内置搜索 network search domains native search" },
    { id: "extensions", label: ["扩展", "Extensions"], icon: Blocks },
    { id: "mcp", label: ["MCP 服务器", "MCP servers"], icon: Waypoints, searchOnly: true, keywords: "工具 tools" },
    { id: "lsp", label: ["语言服务器", "Language servers"], icon: CodeXml, searchOnly: true, keywords: "代码智能 lsp code intelligence" },
    { id: "plugins", label: ["插件", "Plugins"], icon: Puzzle, searchOnly: true, keywords: "plugin zip" },
    { id: "skills", label: ["技能", "Skills"], icon: PackageSearch, keywords: "技能包 发布者 信任 安装 skill package publisher trust" },
    { id: "environment", label: ["执行环境", "Execution environment"], icon: Box, keywords: "docker sbx sandbox local 本机 沙箱 容器 镜像" },
    { id: "terminal", label: ["内置终端", "Terminal"], icon: Terminal, searchOnly: true, keywords: "shell powershell pwsh cmd 终端授权" },
    { id: "verification", label: ["验证", "Verification"], icon: ListChecks, searchOnly: true, keywords: "测试 检查 test verify" },
    { id: "connections", label: ["连接概览", "Connections"], icon: PlugZap, keywords: "连接诊断 检查连接 环境 审阅 github review check connection" },
  ] },
  { label: ["任务", "Tasks"], items: [
    { id: "task-configuration", label: ["任务配置", "Task configuration"], icon: SlidersHorizontal, keywords: "预算 限制 项目 budget project limits" },
    { id: "permissions", label: ["任务权限", "Task permissions"], icon: ShieldCheck, keywords: "审批 授权 访问权限 approval access" },
    { id: "execution", label: ["执行权限", "Execution permissions"], icon: Terminal, searchOnly: true, keywords: "命令 command" },
    { id: "browser", label: ["浏览器", "Browser"], icon: Monitor, searchOnly: true, keywords: "cdp chrome edge" },
    { id: "services", label: ["开发服务", "Development services"], icon: Server, searchOnly: true, keywords: "服务端口 ports" },
  ] },
];
const utilities: Entry[] = [
  { id: "archived", label: ["已归档的聊天", "Archived chats"], icon: ArchiveRestore, keywords: "还原 恢复 restore" },
  { id: "about", label: ["关于", "About"], icon: Info, keywords: "版本 许可 诊断 断开连接 diagnostics disconnect license version" },
];

export function V2SettingsSidebar({ section, onBack, onSelect }: {
  section: V2SettingsSection;
  onBack: () => void;
  onSelect: (section: V2SettingsSection) => void;
}) {
  const { t } = useLocale();
  const [search, setSearch] = useState("");
  const nav = useRef<HTMLElement>(null);
  const searchField = useRef<HTMLInputElement>(null);
  const query = search.trim().toLowerCase();
  const matches = (item: Entry) => query
    ? [...item.label, item.keywords ?? ""].some((term) => term.toLowerCase().includes(query))
    : !item.searchOnly;
  const results = (query ? [...groups, { label: ["应用信息", "App information"] as [string, string], items: utilities }] : groups)
    .map((group) => ({ ...group, items: group.items.filter(matches) })).filter(({ items }) => items.length);
  const select = (id: V2SettingsSection) => {
    // Search-only results disappear when the category list returns.
    if (query) searchField.current?.focus({ preventScroll: true });
    setSearch("");
    onSelect(id);
  };
  useLayoutEffect(() => {
    if (!query) nav.current?.querySelector('[aria-current="page"]')?.scrollIntoView?.({ block: "nearest" });
    else if (nav.current) nav.current.scrollTop = 0;
  }, [query, section]);
  const itemButton = ({ id, label, icon: Icon }: Entry) => {
    const active = (query ? section : settingsCategory(section)) === id;
    return <button aria-current={active ? "page" : undefined} className={active ? "is-active" : ""}
      key={id} onClick={() => select(id)} type="button">
      <Icon aria-hidden="true" size={16} />{t(...label)}</button>;
  };
  return <aside className="v2-sidebar v2-settings-sidebar">
    <button className="v2-settings-back" onClick={onBack} type="button">
      <ArrowLeft aria-hidden="true" size={16} />{t("返回应用", "Back to app")}</button>
    <label className="v2-settings-search"><Search aria-hidden="true" size={15} />
      <input aria-label={t("搜索设置", "Search settings")} onChange={(event) => setSearch(event.target.value)}
        onKeyDown={(event) => {
          if (event.nativeEvent.isComposing || !query) return;
          if (event.key === "Escape") {
            event.preventDefault();
            event.stopPropagation();
            setSearch("");
          } else if (event.key === "Enter" && results.length) {
            // Some IMEs clear isComposing before the Enter that confirms a candidate.
            if (event.keyCode === 229) return;
            event.preventDefault();
            select(results[0].items[0].id);
          }
        }} placeholder={t("搜索设置", "Search settings")} ref={searchField} type="search" value={search} /></label>
    <nav aria-label={t("设置分类", "Settings categories")} className="v2-settings-nav" ref={nav}>
      {results.length === 0 && <p className="v2-settings-no-results" role="status">{t("没有匹配的设置", "No matching settings")}</p>}
      {results.map(({ label, items }) => <section key={label[0]}><h2>{t(...label)}</h2>{items.map(itemButton)}</section>)}
    </nav>
    {!query && <div className="v2-settings-archive">{utilities.map(itemButton)}</div>}
  </aside>;
}

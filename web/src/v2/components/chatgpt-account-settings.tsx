import { useEffect, useRef, useState } from "react";
import { useQuery, useQueryClient } from "@tanstack/react-query";
import { ArrowLeft, Copy, ExternalLink, LoaderCircle, LogOut, RefreshCw } from "lucide-react";
import type { ProviderDefinitionView } from "../../api/types";
import type { APIClient } from "../../api/client";
import { chatGPTAuthProtocol, validChatGPTStartURL, type ChatGPTAccountView,
  type ChatGPTAuthStatusView } from "../../api/chatgpt-auth";

import { modelCheckLabel } from "../../components/model-check-label";
import { useLocale, type LocaleText } from "../../lib/locale";

export type V2ReadyModelSource = Pick<ProviderDefinitionView, "id" | "default_model">;
export const chatGPTStatusQueryKey = ["v2", "models", "chatgpt-auth"] as const;
const routesQueryKey = ["v2", "models", "available-routes"] as const;

export function useChatGPTAuthStatus(client: APIClient) {
  const queryClient = useQueryClient();
  const query = useQuery({
    queryKey: chatGPTStatusQueryKey,
    queryFn: ({ signal }) => client.chatGPTAuthStatus(signal),
    enabled: Boolean(client.hasChatGPTAuth),
    retry: false,
    refetchInterval: (query) => query.state.error === null && query.state.data?.login?.state === "waiting" ? 1_000 : false,
    refetchIntervalInBackground: true,
  });
  const loginState = query.data?.login?.state;
  const loginID = query.data?.login?.id;
  useEffect(() => {
    if (loginState !== "succeeded") return;
    void queryClient.invalidateQueries({ queryKey: routesQueryKey });
    void queryClient.invalidateQueries({ queryKey: ["models", "availability"] });
    void queryClient.invalidateQueries({ predicate: (entry) => entry.queryKey[0] === "v2" &&
      entry.queryKey[1] === "thread" && entry.queryKey[3] === "model-route" });
  }, [loginID, loginState, queryClient]);
  return query;
}

const accountStateLabel = (t: LocaleText): Record<ChatGPTAccountView["state"], string> => ({
  connected: t("已连接", "Connected"), signed_out: t("已退出", "Signed out"), verification_pending: t("等待验证", "Awaiting verification"), reauthorization_required: t("需要重新登录", "Sign in again"),
});

export function V2ChatGPTAccountSettings({ client, query, onExit, prepareForDraft = false, onReady }: {
  client: APIClient;
  query: ReturnType<typeof useChatGPTAuthStatus>;
  onExit: () => void;
  prepareForDraft?: boolean;
  onReady?: (source: V2ReadyModelSource) => void;
}) {
  const queryClient = useQueryClient();
  const { t } = useLocale();
  const status = client.hasChatGPTAuth && !query.isError ? query.data : undefined;
  const [selectedID, setSelectedID] = useState("");
  const [selectedModel, setSelectedModel] = useState("");
  const [working, setWorking] = useState("");
  const [error, setError] = useState("");
  const [showLink, setShowLink] = useState(false);
  const [notice, setNotice] = useState("");
  const mounted = useRef(true);
  const operation = useRef(false);
  const backRef = useRef<HTMLButtonElement>(null);
  const accounts = status?.accounts ?? [];
  const selected = accounts.find((account) => account.id === selectedID) ??
    accounts.find((account) => account.state === "connected") ?? accounts[0];
  const model = selected?.models.find((item) => item.id === selectedModel)?.id ?? selected?.models[0]?.id ?? "";
  const waiting = status?.login?.state === "waiting";
  const enabled = Boolean(client.hasChatGPTAuth && status?.available && !query.isError);
  const locked = Boolean(working);

  useEffect(() => {
    mounted.current = true;
    backRef.current?.focus();
    return () => { mounted.current = false; };
  }, []);

  const loginID = status?.login?.account_id;
  const loginState = status?.login?.state;
  useEffect(() => {
    if (loginState !== "succeeded") return;
    if (loginID) { setSelectedID(loginID); setSelectedModel(""); }
  }, [loginID, loginState]);

  const refreshRoutes = () => Promise.all([
    queryClient.invalidateQueries({ queryKey: routesQueryKey }),
    queryClient.invalidateQueries({ queryKey: ["models", "availability"] }),
    queryClient.invalidateQueries({ predicate: (entry) => entry.queryKey[0] === "v2" &&
      entry.queryKey[1] === "thread" && entry.queryKey[3] === "model-route" }),
  ]);

  const act = async (name: string, action: () => Promise<ChatGPTAuthStatusView>) => {
    if (!enabled || operation.current) return;
    operation.current = true;
    setShowLink(false);
    setWorking(name); setError(""); setNotice("");
    await queryClient.cancelQueries({ queryKey: chatGPTStatusQueryKey });
    try {
      const result = await action();
      queryClient.setQueryData(chatGPTStatusQueryKey, result);
      await refreshRoutes();
    } catch (reason) {
      if (mounted.current) setError(reason instanceof Error ? reason.message : t("ChatGPT 账户操作失败，请重试。", "The ChatGPT account action failed. Try again."));
    } finally {
      await query.refetch();
      operation.current = false;
      if (mounted.current) setWorking("");
    }
  };

  const login = (accountID?: string) => act("login", () => client.startChatGPTLogin({
    version: chatGPTAuthProtocol, confirm: true, ...(accountID ? { account_id: accountID } : {}),
  }));

  const checkModel = async () => {
    if (!enabled || waiting || operation.current || selected?.state !== "connected" || !model || !client.hasModelControl) return;
    const provider = selected.provider;
    operation.current = true;
    setWorking("check"); setError(""); setNotice("");
    try {
      const result = await client.qualifyModelHarness({ version: "model_harness_qualification.v1",
        provider, model, confirm_qualification: true });
      if (!mounted.current) return;
      if (result.status !== "qualified" || result.failure_reason !== "none" || !result.harness.root_eligible) {
        const reason = modelCheckLabel(t, result.failure_reason === "none" ? result.status : result.failure_reason);
        setError(t(`模型检查未通过，${reason}。`, `Model check failed. ${reason}.`));
        return;
      }
      const catalog = await client.availableModelRoutes();
      queryClient.setQueryData(routesQueryKey, catalog);
      if (!mounted.current) return;
      if (!catalog.routes.some((route) => route.provider_id === provider && route.model === model && route.selectable)) {
        setError(t("检查完成，但模型尚未确认可用，请稍后重试。", "The model is not yet available. Try again later."));
        return;
      }
      setNotice(t(`${model} 已通过检查。`, `${model} passed the check.`));
      if (prepareForDraft) onReady?.({ id: provider, default_model: model });
    } catch (reason) {
      if (mounted.current) setError(reason instanceof Error ? reason.message : t("模型检查失败，请重试。", "The model check failed. Try again."));
    } finally {
      await query.refetch();
      await refreshRoutes();
      operation.current = false;
      if (mounted.current) setWorking("");
    }
  };

  const copyStartURL = async () => {
    const url = status?.login?.start_url;
    if (!waiting || !validChatGPTStartURL(url)) return;
    setShowLink(false);
    setError("");
    setNotice("");
    try {
      await navigator.clipboard.writeText(url);
      setNotice(t("登录链接已复制，请在系统浏览器中打开。", "Sign-in link copied. Open it in your system browser."));
    } catch { setShowLink(true); setError(t("无法复制链接，请从下方选中本地登录地址后复制。", "Could not copy the link. Select and copy the local sign-in URL below.")); }
  };

  return <section className="v2-chatgpt-settings" aria-labelledby="v2-chatgpt-title">
    <header className="v2-settings-heading v2-provider-editor-heading">
      <button aria-label={t("返回模型选择", "Back to model selection")} disabled={locked} onClick={onExit} ref={backRef} type="button">
        <ArrowLeft aria-hidden="true" size={16} /></button>
      <h1 id="v2-chatgpt-title">{t("ChatGPT 账户", "ChatGPT account")}</h1>
    </header>
    <div className="v2-settings-actions">
      <button className={accounts.length ? "v2-settings-button" : "v2-settings-button is-primary"}
        disabled={!enabled || locked || waiting} onClick={() => void login()} type="button">
        {accounts.length ? t("添加账户", "Add account") : t("登录 ChatGPT", "Continue with ChatGPT")}</button>
      <button className="v2-settings-button" disabled={!enabled || locked}
        onClick={() => void act("usage", () => client.openChatGPTUsage({
          version: chatGPTAuthProtocol, confirm: true,
        }))} type="button"><ExternalLink aria-hidden="true" size={14} />{t("管理用量", "Manage usage")}</button>
    </div>
      {!client.hasChatGPTAuth ? <p className="v2-chatgpt-help">{t("请使用支持 ChatGPT 登录的桌面版本。", "Use a desktop version with ChatGPT sign-in.")}</p>
        : query.isError || status?.available === false ? <div className="v2-chatgpt-help">
          <p role="alert">{query.isError ? t("无法读取 ChatGPT 账户状态。", "Could not read ChatGPT account status.")
            : t("操作系统凭据库当前不可用，请恢复后重新读取。", "The operating system's credential store is unavailable. Restore it and reload.")}</p>
          <button className="v2-settings-button" disabled={query.isFetching || locked} onClick={() => void query.refetch()} type="button">
            {t("重新读取账户", "Reload accounts")}</button></div>
          : !status ? <p className="v2-chatgpt-help" role="status">{t("正在读取账户…", "Loading accounts…")}</p> : null}
      {status?.login && <div className="v2-chatgpt-login" role={status.login.state === "failed" ? "alert" : "status"}>
        <p>{waiting ? <><LoaderCircle aria-hidden="true" className="v2-chatgpt-spinner" size={15} />{t("等待 ChatGPT 登录…", "Waiting for ChatGPT sign-in…")}</>
          : status.login.state === "succeeded" ? t("ChatGPT 登录成功，账户已保存。", "Signed in to ChatGPT. Account saved.")
            : status.login.state === "cancelled" ? t("登录已取消。", "Sign-in cancelled.") : t("ChatGPT 登录失败，请重试。", "ChatGPT sign-in failed. Try again.")}</p>
        {status.login.state === "failed" && status.login.message && <p>{status.login.message}</p>}
        {waiting && <>
          <p>{t("请在系统浏览器完成登录。", "Finish signing in using your system browser.")}</p>
          <div className="v2-settings-actions">
            {validChatGPTStartURL(status.login.start_url) && <button className="v2-settings-button" disabled={locked} onClick={() => void copyStartURL()} type="button">
              <Copy aria-hidden="true" size={14} />{t("复制登录链接", "Copy sign-in link")}</button>}
            <button className="v2-settings-button" disabled={locked || !enabled} onClick={() => void act("cancel", () => client.cancelChatGPTLogin({
              version: chatGPTAuthProtocol, attempt_id: status.login!.id, confirm: true,
            }))} type="button">{t("取消登录", "Cancel sign-in")}</button>
          </div>
          {showLink && validChatGPTStartURL(status.login.start_url) && <code className="v2-chatgpt-local-url">{status.login.start_url}</code>}
        </>}
      </div>}
    {selected && <div className="v2-settings-section">
      <label className="v2-setting-row"><strong>{t("账户", "Account")}</strong>
        <div className="v2-setting-value">
          <select aria-label={t("ChatGPT 账户", "ChatGPT account")} disabled={locked} value={selected.id}
            onChange={(event) => { setSelectedID(event.target.value); setSelectedModel(""); setNotice(""); setError(""); }}>
            {accounts.map((account) => <option key={account.id} value={account.id}>
              {account.label || account.email || t("ChatGPT 账户", "ChatGPT account")} · {accountStateLabel(t)[account.state]}
            </option>)}
          </select>
        </div>
      </label>
      {selected.email && selected.label && selected.email !== selected.label && <p>{selected.email}</p>}
      <label className="v2-setting-row"><strong>{t("模型", "Model")}</strong>
        <div className="v2-setting-value">
          <select aria-label={t("ChatGPT 模型", "ChatGPT models")} disabled={locked || selected.state !== "connected" || !selected.models.length}
              value={model} onChange={(event) => { setSelectedModel(event.target.value); setNotice(""); setError(""); }}>
              {selected.models.length ? selected.models.map((item) => <option key={item.id} value={item.id}>{item.name || item.id}</option>)
            : <option value="">{selected.state === "connected" ? t("请刷新模型", "Refresh models")
              : t("登录后刷新模型", "Sign in to refresh models")}</option>}
          </select>
        </div>
      </label>
      <div className="v2-settings-actions">
              <button className="v2-settings-button" disabled={!enabled || locked || waiting || !["connected", "verification_pending"].includes(selected.state)}
                onClick={() => void act("models", () => client.refreshChatGPTModels({
                  version: chatGPTAuthProtocol, account_id: selected.id, confirm: true,
                }))} type="button"><RefreshCw aria-hidden="true" size={14} />{t("刷新模型", "Refresh models")}</button>
              {selected.state !== "signed_out" && <button className="v2-settings-button danger-quiet" disabled={!enabled || locked || waiting}
                onClick={() => void act("logout", () => client.logoutChatGPTAccount({
                  version: chatGPTAuthProtocol, account_id: selected.id, confirm: true,
                }))} type="button"><LogOut aria-hidden="true" size={14} />{t("退出账户", "Sign out")}</button>}
        {selected.state !== "connected" && <button className="v2-settings-button is-primary" disabled={!enabled || locked || waiting}
          onClick={() => void login(selected.id)} type="button">{t("重新登录", "Sign in again")}</button>}
              <button className="v2-settings-button is-primary" disabled={!enabled || locked || waiting || !client.hasModelControl || selected.state !== "connected" || !model}
                onClick={() => void checkModel()} type="button">{working === "check" ? t("正在检查模型…", "Checking model…") : prepareForDraft ? t("检查并返回任务", "Check and return to task") : t("检查模型", "Check model")}</button>
      </div>
      {selected.state === "connected" && client.hasModelControl && model &&
        <p>{t("检查最多调用两次模型，会占用账户额度。", "The check uses up to two calls from your account quota.")}</p>}
      {!client.hasModelControl && <p>{t("检查模型需要模型管理权限。", "Checking a model requires model management access.")}</p>}
    </div>}
    {locked && working !== "check" && <p role="status">{t("正在处理账户操作…", "Processing account action…")}</p>}
    {error && <p className="v2-chatgpt-error" role="alert">{error}</p>}
    {notice && <p role="status">{notice}</p>}
  </section>;
}

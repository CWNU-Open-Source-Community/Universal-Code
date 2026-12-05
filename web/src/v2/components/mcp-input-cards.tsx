import { useLocale } from "../../lib/locale";
import { useId, useState } from "react";
import { InquirySelect } from "./inquiry-select";
import { useQuery } from "@tanstack/react-query";
import type { APIClient } from "../../api/client";
import { listMCPInputs, respondMCPInput, type MCPInput, type MCPInputField } from "../../api/mcp-inputs";

const inputClientIDs = new WeakMap<APIClient, number>();
let nextInputClientID = 0;
export function inputClientID(client: APIClient): number {
  let id = inputClientIDs.get(client);
  if (id === undefined) { id = ++nextInputClientID; inputClientIDs.set(client, id); }
  return id;
}

export function MCPInputCards({ client, runID }: { client: APIClient; runID: string }) {
  const { t } = useLocale();
  const clientID = inputClientID(client);
  const query = useQuery({ queryKey: ["mcp-inputs", clientID, runID], queryFn: ({ signal }) => listMCPInputs(client, runID, signal), refetchInterval: 1_000, gcTime: 0, retry: false });
  return <>
    {query.data?.filter((input) => Date.parse(input.expires_at) > Date.now()).map((input) => <MCPInputCard key={`${clientID}:${input.id}`} client={client} input={input} onAnswered={() => void query.refetch()} />)}
    {query.isError && <p role="status">{t("MCP 输入请求暂不可用。", "MCP input requests are temporarily unavailable.")}<button type="button" onClick={() => void query.refetch()}>{t("重试", "Retry")}</button></p>}
  </>;
}
function MCPInputCard({ client, input, onAnswered }: { client: APIClient; input: MCPInput; onAnswered: () => void }) {
  const { t } = useLocale();
  const questionID = useId();
  const fields = input.fields ?? [];
  const [values, setValues] = useState<Record<string, unknown>>(() => Object.fromEntries(fields.map((field) => [field.name, defaultFieldValue(field)])));
  const [busy, setBusy] = useState(false);
  const [finished, setFinished] = useState(false);
  const [error, setError] = useState("");
  const answer = async (action: "accept" | "decline" | "cancel") => {
    if (busy || finished || !client.hasExtensionControl) return;
    setBusy(true); setError("");
    const content: Record<string, unknown> = Object.create(null) as Record<string, unknown>;
    for (const field of action === "accept" && input.mode === "form" ? fields : []) {
      const value = values[field.name];
      if (value !== "" && value !== undefined) {
        if (field.type === "number" || field.type === "integer") {
          const numeric = Number(value);
          if (!Number.isFinite(numeric) || (field.type === "integer" && !Number.isSafeInteger(numeric))) {
            setError(t("请输入有效数字；整数必须在浏览器可精确表示的范围内。", "Enter a valid number. Integers must be within the browser's exact numeric range.")); setBusy(false); return;
          }
          content[field.name] = numeric;
        } else content[field.name] = value;
      }
    }
    // Keep answers out of React Query's mutation cache and clear local state as
    // soon as the single HTTP attempt starts. A failed POST is never retried.
    setValues({});
    try { await respondMCPInput(client, input, action, action === "accept" && input.mode === "form" ? content : undefined); setFinished(true); onAnswered(); }
    catch { setError(t("未能确认答复已送达，请刷新请求状态后再决定；原输入已清空。", "Delivery is unconfirmed. Refresh the request before deciding again; the original input was cleared.")); onAnswered(); }
    finally { setBusy(false); }
  };
  if (finished) return null;
  const disabled = busy || !client.hasExtensionControl;
  const source = ["MCP", input.server_name, input.server_name !== input.server_id && input.server_id, input.method].filter(Boolean).join(" · ");
  const update = (name: string, value: unknown) => setValues((old) => ({ ...old, [name]: value }));
  return <form aria-labelledby={questionID} className="v2-approval-card v2-mcp-input" onSubmit={(event) => { event.preventDefault(); void answer("accept"); }}>
    <header className="v2-approval-source">{source}</header>
    <h3 className="v2-approval-question" id={questionID}>{input.message}</h3>
    {input.mode === "url" && <a className="v2-inquiry-url" href={input.url} target="_blank" rel="noopener noreferrer">
      {t(`前往 ${input.host} 授权`, `Authorize at ${input.host}`)}
    </a>}
    {input.mode === "form" && fields.length > 0 && <div className="v2-inquiry-fields">
      {fields.map((field, index) => {
        const descriptionID = field.description ? `${questionID}-description-${index}` : undefined;
        return <div className="v2-inquiry-field" key={field.name}>
          <label className={field.type === "boolean" ? "v2-mcp-checkbox" : undefined}>
            <span>{field.title}{field.required && t("（必填）", " (required)")}</span>
            <InputControl field={field} disabled={disabled} descriptionID={descriptionID}
              value={values[field.name]} update={(value) => update(field.name, value)} />
          </label>
          {field.description && <p className="v2-inquiry-description" id={descriptionID}>{field.description}</p>}
        </div>;
      })}
    </div>}
    {error && <p role="alert">{error}</p>}
    {!client.hasExtensionControl && <p>{t("此连接只能查看输入请求，请使用具有控制权限的连接答复。", "This connection can only view input requests. Use a connection with control permission to reply.")}</p>}
    <footer className="v2-approval-actions">
      <button className="secondary" type="button" disabled={disabled} onClick={() => void answer("decline")}>{t("拒绝提供", "Decline")}</button>
      <button className="secondary" type="button" disabled={disabled} onClick={() => void answer("cancel")}>{t("取消交互", "Cancel interaction")}</button>
      <button className="primary" type="submit" disabled={disabled}>{input.mode === "url" ? t("已完成", "Completed") : t("提交答复", "Submit reply")}</button>
    </footer>
  </form>;
}

function defaultFieldValue(field: MCPInputField): unknown {
  if (field.default !== undefined) return field.default;
  if (field.type === "boolean") return false;
  if (field.type === "array") return [];
  return "";
}
function InputControl({ field, value, disabled, descriptionID, update }: {
  field: MCPInputField; value: unknown; disabled: boolean; descriptionID?: string; update: (value: unknown) => void;
}) {
  const { t } = useLocale();
  const attributes = { disabled, "aria-describedby": descriptionID };
  if (field.type === "boolean") return <input {...attributes} type="checkbox" checked={value === true} onChange={(event) => update(event.target.checked)} />;
  if (field.enum?.length) return <InquirySelect {...attributes} multiple={field.type === "array"} required={field.required}
    value={(value ?? defaultFieldValue(field)) as string | string[]}
    onChange={(event) => update(field.type === "array" ? Array.from(event.target.selectedOptions, (option) => option.value) : event.target.value)}>
    {field.type !== "array" && <option value="">{t("请选择", "Choose an option")}</option>}
    {field.enum.map((option, index) => <option key={option} value={option}>{field.enum_titles?.[index] || option}</option>)}
  </InquirySelect>;
  return <input {...attributes} type={field.type === "string" ? "text" : "number"} step={field.type === "integer" ? 1 : "any"}
    required={field.required} maxLength={32768} value={String(value ?? "")} onChange={(event) => update(event.target.value)} />;
}

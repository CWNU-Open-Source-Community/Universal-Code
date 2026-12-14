import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { useId, useRef, useState } from "react";
import { Tag } from "lucide-react";
import type { APIClient } from "../api/client";
import { useLocale } from "../lib/locale";
import { SettingsDialog } from "../v2/components/settings-ui";

const maxDocumentBytes = 64 * 1024;
const usd = (micros: number) => String(micros / 1_000_000);

export function PriceSnapshotsSection({ client, initialOpen = false }: { client: APIClient; initialOpen?: boolean }) {
  const { t, locale } = useLocale();
  const queryClient = useQueryClient();
  const [open, setOpen] = useState(initialOpen);
  const trigger = useRef<HTMLButtonElement>(null);
  const tableSelector = useRef<HTMLSelectElement>(null);
  const [document, setDocument] = useState("");
  const inputID = useId();
  const fileInput = useRef<HTMLInputElement>(null);
  const [reading, setReading] = useState(false);
  const [fileError, setFileError] = useState("");
  const [selectedID, setSelectedID] = useState("");
  const canImport = client.hasControl && client.hasModelControl;
  const query = useQuery({
    queryKey: ["models", "prices"],
    queryFn: ({ signal }) => client.listPriceSnapshots(signal),
    enabled: open,
  });
  const importMutation = useMutation({
    mutationFn: () => client.importPriceSnapshot({ version: "price_snapshot.v1", document: document.trim() },
      `web-price-import-${globalThis.crypto.randomUUID()}`),
    onSuccess: async (result) => {
      setDocument("");
      setSelectedID(result.id);
      await queryClient.invalidateQueries({ queryKey: ["models", "prices"] });
    },
  });
  const items = query.data?.items ?? [];
  const snapshot = items.find((entry) => entry.id === selectedID) ?? items[0];
  const sizeError = t("价格文档不能超过 64 KiB。", "Pricing documents cannot exceed 64 KiB.");
  const tooLarge = document.length > maxDocumentBytes || new TextEncoder().encode(document).length > maxDocumentBytes;
  const busy = reading || importMutation.isPending;
  const loadFile = async (file: File) => {
    importMutation.reset();
    if (file.size > maxDocumentBytes) return setFileError(sizeError);
    setReading(true);
    try {
      // Preserve integer prices exactly. Only the explicit Import action sends the original text.
      const text = new TextDecoder("utf-8", { fatal: true }).decode(await file.arrayBuffer());
      JSON.parse(text);
      setFileError("");
      setDocument(text);
    } catch {
      setFileError(t("无法读取价格表，请选择 UTF-8 编码的 JSON 文件。", "Choose a readable UTF-8 JSON file."));
    } finally {
      setReading(false);
    }
  };
  const title = t("模型价格", "Model pricing");
  const close = () => { setOpen(false); setFileError(""); importMutation.reset(); };

  return <>
    <button className="v2-settings-button" onClick={() => setOpen(true)} ref={trigger} type="button">
      <Tag aria-hidden="true" size={15} />{title}
    </button>
    <SettingsDialog open={open} title={title} onClose={close} busy={busy} returnFocusRef={trigger} wide
      initialFocusRef={query.isSuccess ? tableSelector : undefined}
      footer={canImport && <button className="v2-settings-button is-primary"
        disabled={busy || !document.trim() || tooLarge || Boolean(fileError)}
        onClick={() => importMutation.mutate()} type="button">
        {importMutation.isPending ? t("导入中…", "Importing…") : t("导入价格表", "Import price table")}
      </button>}>
      <div className="v2-model-pricing">
        {query.isLoading && <p role="status">{t("正在加载价格…", "Loading prices…")}</p>}
        {query.isError && <div className="v2-settings-actions" role="alert">{query.error.message}
          <button className="v2-settings-button" disabled={query.isFetching} onClick={() => void query.refetch()} type="button">
            {t("重试", "Retry")}</button></div>}
        {query.isSuccess && !snapshot && !canImport &&
          <p>{t("还没有价格数据。导入需要控制和模型管理权限。", "No prices yet. Importing requires control and model management access.")}</p>}
        {snapshot && <>
          <label>{t("价格表", "Price table")}
            <select value={snapshot.id} ref={tableSelector} onChange={(event) => setSelectedID(event.target.value)}>
              {items.map((item) => <option key={item.id} value={item.id}>{item.id}</option>)}
            </select>
          </label>
          <p>{t(`${snapshot.entry_count} 条价格，有效期`, `${snapshot.entry_count} ${snapshot.entry_count === 1 ? "price" : "prices"}, valid`)}
            {" "}{new Date(snapshot.valid_from).toLocaleDateString(locale)} – {new Date(snapshot.valid_until).toLocaleDateString(locale)}</p>
          <div className="v2-model-price-list" tabIndex={0}>
            <table>
              <caption>{t("每百万 token 的价格（美元）", "USD per million tokens")}</caption>
              <thead><tr><th>{t("模型", "Model")}</th><th>{t("输入", "Input")}</th><th>{t("输出", "Output")}</th></tr></thead>
              <tbody>{snapshot.entries.map((entry) => <tr key={`${entry.provider}/${entry.model}`}>
                <th scope="row">{entry.provider} / {entry.model}</th>
                <td>{usd(entry.input_per_million_micros)}</td><td>{usd(entry.output_per_million_micros)}</td>
              </tr>)}</tbody>
            </table>
          </div>
        </>}
        {canImport && <>
          <div className="v2-price-source">
            <label htmlFor={inputID}>{t("价格文档", "Pricing document")}</label>
            <input type="file" accept=".json,application/json" hidden ref={fileInput} disabled={busy}
              onChange={(event) => {
                const file = event.currentTarget.files?.[0];
                event.currentTarget.value = "";
                if (file) void loadFile(file);
              }} />
            <button className="v2-settings-button" type="button" disabled={busy} onClick={() => fileInput.current?.click()}>
              {t("选择 JSON 文件", "Choose JSON file")}</button>
          </div>
          <textarea id={inputID} onChange={(event) => { setDocument(event.target.value); setFileError(""); importMutation.reset(); }}
            spellCheck={false} disabled={busy} aria-invalid={tooLarge}
            placeholder={t("粘贴价格表 JSON（price_snapshot.v1）", "Paste pricing JSON (price_snapshot.v1)")}
            rows={5} value={document} />
          <p>{t("导入的价格用于估算任务费用。", "Imported prices are used for task cost estimates.")}</p>
          {(fileError || tooLarge) && <p role="alert">{fileError || sizeError}</p>}
          {importMutation.isError && <p role="alert">{importMutation.error.message}</p>}
          {importMutation.isSuccess && <p role="status">{importMutation.data.replayed
            ? t("这份价格表已导入，当前计价保持不变。", "This table was already imported. Current pricing is unchanged.")
            : t("已导入价格表。", "Prices imported.")}</p>}
        </>}
      </div>
    </SettingsDialog>
  </>;
}

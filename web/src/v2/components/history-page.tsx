import { useLocale } from "../../lib/locale";
import type { APIClient } from "../../api/client";
import { HistoryRecordBrowser, type HistoryRecordPosition, type OpenHistoryRecord } from "./history-record-browser";

export function V2HistoryPage({ client, initialPosition, onOpenRecord }: {
  client: APIClient;
  initialPosition?: HistoryRecordPosition;
  onOpenRecord: OpenHistoryRecord;
}) {
  const { t } = useLocale();
  return <main className="v2-history-page v2-page-scroll">
    <div className="v2-page-column">
      <h1>{t("历史记录", "History")}</h1>
      <HistoryRecordBrowser client={client} initialPosition={initialPosition} onOpen={onOpenRecord} />
    </div>
  </main>;
}

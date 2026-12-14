import { useQuery } from "@tanstack/react-query";
import type { APIClient } from "../api/client";
import type { BrowserSafeWebReadiness } from "../api/types";
import { useLocale } from "../lib/locale";
import { localUIMessage } from "../lib/local-ui-message";

const product = "chrome";
const reasons: Record<NonNullable<BrowserSafeWebReadiness["blocking_reason"]>, [string, string]> = {
  evidence_missing: ["暂无隔离检查结果。", "No isolation check is on record."],
  evidence_version_mismatch: ["检查结果的格式已变更。", "The check uses a different report format."],
  executable_identity_mismatch: ["检查结果来自另一个浏览器版本。", "The check covers a different browser executable."],
  acceptance_mismatch: ["检查结果与当前验收条件不符。", "The check uses different acceptance criteria."],
  policy_version_mismatch: ["检查使用了不同的隔离策略。", "The check used a different isolation policy."],
  adapter_mismatch: ["检查使用了不同的浏览器适配器。", "The check used a different browser adapter."],
  platform_mismatch: ["检查结果来自其他系统或架构。", "The check is for another operating system or architecture."],
  evidence_not_passed: ["隔离检查未通过。", "Isolation checks failed."],
  review_missing: ["检查结果尚未审核。", "The isolation check is awaiting review."],
  review_binding_mismatch: ["审核记录与本次检查不匹配。", "The review covers another isolation check."],
  review_not_accepted: ["隔离检查结果未获批准。", "The isolation check was not approved."],
  evidence_expired: ["检查结果已过期，需要重新检测。", "The isolation check has expired. Run a new check."],
};

export function SafeWebReadinessPanel({ client }: { client: APIClient }) {
  const { t } = useLocale();
  const query = useQuery({
    queryKey: ["safe-web-readiness", product],
    queryFn: ({ signal }) => client.safeWebReadiness(product, signal),
    retry: false,
  });
  const reason = query.data?.blocking_reason;
  const label = t("Chrome 浏览器隔离", "Chrome isolation");
  return <section className="safe-web-readiness" aria-label={label}>
    <div>
      <strong>{label}</strong>
      {query.isError ? <p role="alert">{localUIMessage(query.error.message, t)}</p>
        : <p role="status">{query.isPending ? t("正在读取检查结果…", "Loading check…")
          : query.data.ready ? t("隔离检查已通过。", "Isolation checks passed.")
            : reason ? t(...reasons[reason]) : t("尚未通过隔离检查。", "Isolation checks have not passed.")}</p>}
    </div>
    <button className="v2-settings-button" aria-disabled={query.isFetching}
      onClick={() => { if (!query.isFetching) void query.refetch(); }} type="button">
      {query.isFetching ? t("正在刷新…", "Refreshing…") : t("刷新状态", "Refresh status")}</button>
  </section>;
}

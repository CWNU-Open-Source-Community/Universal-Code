import type { ModelHarnessQualificationView, ProviderDiagnosticView } from "../api/types";
import type { LocaleText } from "../lib/locale";

export function modelCheckLabel(t: LocaleText, status: string) {
  const labels: Record<string, [string, string]> = {
    not_configured: ["未配置", "Not configured"],
    invalid_configuration: ["配置有误", "Invalid configuration"],
    available: ["可用", "Available"],
    protocol_mismatch: ["协议不兼容", "Incompatible protocol"],
    auth_failed: ["身份验证失败", "Authentication failed"],
    // The saved check has no HTTP code and also covers responses from a failing server.
    network_failed: ["上次连接检查未通过", "Last connection check failed"],
    network: ["网络连接失败", "Network connection failed"],
    rate_limit: ["供应商限流", "Rate limited"],
    capacity: ["供应商额度或容量不足，请检查账单或服务状态", "Check the provider's quota, billing or service capacity"],
    model_unsupported: ["模型不受支持", "Unsupported model"],
    response_incomplete: ["响应未完成", "Incomplete response"],
    model_not_found: ["模型不存在", "Model not found"],
    context_limit: ["输入超出上下文窗口", "Input exceeds context window"],
    output_limit: ["输出达到长度上限", "Output limit reached"],
    replay_limit: ["回复超出本地续接上限（1 MiB），请降低推理强度或分步继续", "The response exceeded the local replay limit (1 MiB). Lower the reasoning effort or continue in smaller steps"],
    paused: ["模型暂停", "Model paused"],
    refusal: ["模型拒绝请求", "Model refused the request"],
    reachable: ["连接正常", "Connected"],
    unreachable: ["连接失败", "Connection failed"],
    qualified: ["验证通过", "Verified"],
    incompatible: ["协议不兼容", "Incompatible protocol"],
  };
  const alias: Record<string, string> = {
    authentication: "auth_failed", protocol_incompatible: "protocol_mismatch",
  };
  const label = labels[alias[status] ?? status];
  return label ? t(...label) : t("请检查模型配置后重试", "Check the model settings and try again");
}

export function modelCheckResultLabel(t: LocaleText, result: ProviderDiagnosticView | ModelHarnessQualificationView) {
  if (result.failure_reason === "none") return modelCheckLabel(t, result.status);
  const http = result.upstream_http_status;
  if (http === 402) return t("模型服务要求付款（HTTP 402），请检查账户余额", "Payment required (HTTP 402). Check the account balance.");
  if ("suggested_transport" in result && result.suggested_transport === "openai_responses") {
    return t("此模型使用 OpenAI Responses", "This model uses OpenAI Responses") + (http ? ` · HTTP ${http}` : "");
  }
  // A received HTTP response is distinct from failure to reach the endpoint.
  if (http && (result.failure_reason === "network" || (http >= 500 && result.failure_reason === "protocol_incompatible"))) {
    return t(`供应商返回 HTTP ${http}，请稍后重试`, `Provider returned HTTP ${http}. Try again later`);
  }
  const reason = modelCheckLabel(t, result.failure_reason);
  return http ? `${reason} · HTTP ${http}` : reason;
}

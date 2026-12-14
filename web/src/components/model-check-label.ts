import type { LocaleText } from "../lib/locale";

export function modelCheckLabel(t: LocaleText, status: string) {
  const labels: Record<string, [string, string]> = {
    not_configured: ["未配置", "Not configured"],
    invalid_configuration: ["配置有误", "Invalid configuration"],
    available: ["可用", "Available"],
    protocol_mismatch: ["协议不兼容", "Incompatible protocol"],
    auth_failed: ["身份验证失败", "Authentication failed"],
    network_failed: ["网络连接失败", "Network connection failed"],
    rate_limit: ["供应商限流", "Rate limited"],
    capacity: ["供应商额度或容量不足，请检查账单或服务状态", "Check the provider's quota, billing or service capacity"],
    model_unsupported: ["模型不受支持", "Unsupported model"],
    response_incomplete: ["响应未完成", "Incomplete response"],
    model_not_found: ["模型不存在", "Model not found"],
    context_limit: ["输入超出上下文窗口", "Input exceeds context window"],
    output_limit: ["输出达到长度上限", "Output limit reached"],
    paused: ["模型暂停", "Model paused"],
    refusal: ["模型拒绝请求", "Model refused the request"],
    reachable: ["连接正常", "Connected"],
    unreachable: ["连接失败", "Connection failed"],
    qualified: ["验证通过", "Verified"],
    incompatible: ["协议不兼容", "Incompatible protocol"],
  };
  const alias: Record<string, string> = {
    authentication: "auth_failed", network: "network_failed", protocol_incompatible: "protocol_mismatch",
  };
  const label = labels[alias[status] ?? status];
  return label ? t(...label) : t("请检查模型配置后重试", "Check the model settings and try again");
}

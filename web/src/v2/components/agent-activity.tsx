import { CircleAlert, CircleDot } from "lucide-react";
import { useEffect, useState } from "react";
import { useLocale } from "../../lib/locale";
import type { AgentActivity } from "../projection/agent-activity";
import { AgentOrb } from "./agent-orb";
import "./agent-activity.css";

function ModelElapsed({ startedAt }: { startedAt: number }) {
  const { t } = useLocale();
  const [now, setNow] = useState(Date.now);
  useEffect(() => {
    let timer: number | undefined;
    const tick = () => setNow(Date.now());
    const sync = () => {
      window.clearInterval(timer);
      if (document.visibilityState === "hidden") return;
      tick();
      timer = window.setInterval(tick, 1000);
    };
    sync();
    document.addEventListener("visibilitychange", sync);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", sync);
    };
  }, []);
  const seconds = Math.max(0, Math.floor((now - startedAt) / 1000));
  return <span role="timer" aria-live="off" aria-label={t("模型请求用时", "Model request duration")}>
    {Math.floor(seconds / 60)}:{String(seconds % 60).padStart(2, "0")}
  </span>;
}

export function V2AgentActivity({ activity }: { activity: AgentActivity | null }) {
  if (!activity) return null;
  return <div className={`v2-agent-activity${activity.attention ? " needs-attention" : ""}`}>
    {activity.mode ? <AgentOrb mode={activity.mode} />
      : activity.attention ? <CircleAlert size={16} aria-hidden="true" />
        : <CircleDot size={16} aria-hidden="true" />}
    <span role="status" aria-live="polite" aria-atomic="true">{activity.label}</span>
    {activity.modelStartedAt !== undefined && <ModelElapsed key={activity.modelStartedAt} startedAt={activity.modelStartedAt} />}
  </div>;
}

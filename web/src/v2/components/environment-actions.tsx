import { createContext, useContext, type ReactNode } from "react";
import { createPortal } from "react-dom";
import "./environment-settings.css";

export type EnvironmentTab = "runtime" | "terminal" | "verification";

export const EnvironmentHeader = createContext<{ tab: EnvironmentTab; target: HTMLDivElement | null } | null>(null);

// Verification also appears in the task inspector, which has no settings header.
export function EnvironmentActions({ tab, children }: { tab: EnvironmentTab; children: ReactNode }) {
  const header = useContext(EnvironmentHeader);
  if (!header) return <div className="v2-settings-actions">{children}</div>;
  return header.tab === tab && header.target ? createPortal(children, header.target) : null;
}

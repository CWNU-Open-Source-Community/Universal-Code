import { useLocale } from "../lib/locale";
import brandMark from "../assets/universal-code-mark.png";

type UniversalCodeBrandVariant = "compact" | "hero" | "icon";

export function UniversalCodeBrand({ className = "", variant = "compact" }: {
  className?: string;
  variant?: UniversalCodeBrandVariant;
}) {
  const { locale } = useLocale();
  const iconOnly = variant === "icon";
  const displayName = "Universal-Code";
  return (
    <span aria-label={displayName} className={`universal-code-brand universal-code-brand-${variant} ${className}`.trim()}
      role="img">
      <img alt="" aria-hidden="true" className="universal-code-brand-icon" src={brandMark} />
      {!iconOnly && <span aria-hidden="true" className="universal-code-brand-copy">
        <strong><span className="universal-code-brand-name universal-code-brand-name-latin" lang="en">{displayName}</span></strong>
        <small>{locale === "zh-CN" ? <>
          <span lang="en">Agent</span><span lang="zh-CN">工作台</span>
        </> : <span lang="en">Agent Workbench</span>}</small>
      </span>}
    </span>
  );
}

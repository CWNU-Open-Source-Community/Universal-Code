import { ChevronDown } from "lucide-react";
import type { ComponentProps } from "react";

export function InquirySelect(props: ComponentProps<"select">) {
  return <span className="v2-inquiry-select">
    <select {...props} />
    {!props.multiple && <ChevronDown size={14} aria-hidden="true" />}
  </span>;
}

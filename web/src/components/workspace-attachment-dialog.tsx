import { FolderOpen, X } from "lucide-react";
import { createPortal } from "react-dom";
import type { APIClient } from "../api/client";
import { useLocale } from "../lib/locale";
import { WorkspaceExplorer } from "./workspace-explorer";
import { useFileEditLeave } from "./file-edit-drafts";
import { useModalFocusTrap } from "../hooks/use-modal-focus-trap";

export function WorkspaceAttachmentDialog({ client, open, onClose: close, runID, workspaceID }: {
  client: APIClient;
  open: boolean;
  onClose: () => void;
  runID: string;
  workspaceID: string;
}) {
  const { t } = useLocale();
  const leave = useFileEditLeave();
  const onClose = () => leave(close);
  const dialogRef = useModalFocusTrap<HTMLElement>(open, onClose, false, undefined, { isolateBackground: true });
  if (!open) return null;
  return createPortal(<div className="desktop-dialog-backdrop workspace-attachment-backdrop" role="presentation" onMouseDown={(event) => {
    if (event.currentTarget !== event.target || event.button !== 0) return;
    event.preventDefault();
    onClose();
  }}>
    <section aria-labelledby="workspace-attachment-title" aria-modal="true"
      className="desktop-dialog workspace-attachment-dialog" ref={dialogRef}
      role="dialog" tabIndex={-1}>
      <header>
        <div><span className="dialog-icon"><FolderOpen aria-hidden="true" size={17} /></span>
          <div><h2 id="workspace-attachment-title">{t("文件和文件夹", "Files and folders")}</h2>
            <small>{t("工作区证据浏览器", "Workspace evidence browser")}</small></div></div>
        <button aria-label={t("关闭", "Close")} className="icon-button" onClick={onClose}
          title={t("关闭", "Close")} type="button"><X aria-hidden="true" size={16} /></button>
      </header>
      <div className="workspace-attachment-body">
        <WorkspaceExplorer client={client} runID={runID} workspaceID={workspaceID} />
      </div>
    </section>
  </div>, document.body);
}

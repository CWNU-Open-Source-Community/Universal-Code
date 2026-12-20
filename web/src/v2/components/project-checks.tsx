import { useState } from "react";
import { useLocale } from "../../lib/locale";
import type { APIClient } from "../../api/client";
import { ProjectActions } from "./project-actions";
import { ProjectHooks } from "./project-hooks";
import { ProjectPreparation } from "./project-preparation";

interface ProjectChecksProps {
  client: APIClient;
  runID: string;
  threadID: string;
  working?: boolean;
  onFeedback?: (context: string) => void;
}

export function ProjectChecks(props: ProjectChecksProps) {
  return <ProjectChecksForRun key={props.client.baseURL + ":" + props.runID} {...props} />;
}

function ProjectChecksForRun(props: ProjectChecksProps) {
  const { t } = useLocale();
  const [preparedTarget, setPreparedTarget] = useState<string>();
  // Undefined means follow preparation; an explicitly empty value means root.
  const [manualTarget, setManualTarget] = useState<string>();
  const testTarget = manualTarget ?? preparedTarget ?? "";
  return <>
    <ProjectPreparation {...props} onPrepared={setPreparedTarget} />
    <ProjectHooks client={props.client} threadID={props.threadID} />
    {manualTarget !== undefined && preparedTarget !== undefined && <button type="button"
      className="v2-setting-link" onClick={() => setManualTarget(undefined)}>
      {t(`使用已准备的测试目录：${preparedTarget}`, `Use prepared test directory: ${preparedTarget}`)}</button>}
    <ProjectActions {...props} testTarget={testTarget} onTestTargetChange={setManualTarget} />
  </>;
}

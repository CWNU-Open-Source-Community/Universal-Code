import { hasExactKeys, validWorkspaceDirectoryPath } from "../api/client/validation";

export interface NativeStorageBridge {
  GetStorageLocations: () => Promise<unknown>;
  ChooseApplicationDirectory: () => Promise<unknown>;
  ScheduleDataMigration: (handle: string) => Promise<void>;
  CancelDataMigration: () => Promise<void>;
  ResetProjectlessDirectory: () => Promise<unknown>;
  OpenStorageDirectory: (kind: "data" | "workspace") => Promise<void>;
}

export interface ApplicationDirectory {
  directory: string;
  pending: string;
  managed: boolean;
  failed: boolean;
}

export interface DirectoryChoice {
  handle: string;
  path: string;
}

export async function readStorageLocations(bridge: NativeStorageBridge): Promise<ApplicationDirectory> {
  const value = await bridge.GetStorageLocations();
  if (!hasExactKeys(value, ["directory", "pending", "managed", "failed"]) ||
    !validWorkspaceDirectoryPath(value.directory) || !(value.pending === "" || validWorkspaceDirectoryPath(value.pending)) ||
    typeof value.managed !== "boolean" || typeof value.failed !== "boolean" || (value.managed && value.pending) ||
    (value.failed && !value.pending)) throw new Error("storage_unavailable");
  return { directory: value.directory, pending: value.pending, managed: value.managed, failed: value.failed };
}

export async function chooseApplicationDirectory(bridge: NativeStorageBridge): Promise<DirectoryChoice | null> {
  const result = await bridge.ChooseApplicationDirectory();
  if (!hasExactKeys(result, ["status", "selection"])) throw new Error("storage_invalid");
  if (result.status === "cancelled" && result.selection === null) return null;
  const value = result.selection;
  if (result.status !== "selected" || !hasExactKeys(value, ["handle", "directory_path", "name"]) ||
    typeof value.handle !== "string" || !/^[a-f0-9]{64}$/u.test(value.handle) ||
    !validWorkspaceDirectoryPath(value.directory_path) || value.name !== "") throw new Error("storage_invalid");
  return { handle: value.handle, path: value.directory_path };
}

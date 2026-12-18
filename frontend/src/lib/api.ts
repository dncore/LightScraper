import * as backend from '../../wailsjs/go/app/App';
import type {
  app as AppModels,
  health as HealthModels,
  provider as ProviderModels,
  service as ServiceModels,
  store as StoreModels,
  tasks as TaskModels,
} from '../../wailsjs/go/models';

/** Recursively strips generated helper methods so plain JSON objects type-check. */
type Plain<T> = T extends (infer U)[]
  ? Plain<U>[]
  : T extends object
    ? {
        [K in keyof T as T[K] extends (...args: never[]) => unknown ? never : K]: Plain<T[K]>;
      }
    : T;

export type AppInfo = Plain<AppModels.AppInfo>;
export type PingResult = Plain<AppModels.PingResult>;
export type ROMListResult = Plain<AppModels.ROMListResult>;
export type State = Plain<ServiceModels.State>;
export type ROMDetail = Plain<ServiceModels.ROMDetail>;
export type ScrapeOptions = Plain<ServiceModels.ScrapeOptions>;
export type ApplyOptions = Plain<ServiceModels.ApplyOptions>;
export type ApplySummary = Plain<ServiceModels.ApplySummary>;
export type SystemRecord = Plain<StoreModels.System>;
export type ROM = Plain<StoreModels.ROM>;
export type ROMFilter = Plain<StoreModels.ROMFilter>;
export type MediaAsset = Plain<StoreModels.MediaAsset>;
export type ApplyLogEntry = Plain<StoreModels.ApplyLogEntry>;
export type Task = Plain<TaskModels.Task>;
export type HealthReport = Plain<HealthModels.Report>;
export type HealthIssue = Plain<HealthModels.Issue>;
export type ProviderInfo = Plain<ProviderModels.Info>;

/**
 * Thin wrapper around Wails-generated Go bindings so views and tests depend on
 * one stable module. No provider credentials cross this boundary.
 */
export const api = {
  getAppInfo: () => backend.GetAppInfo() as Promise<AppInfo>,
  ping: () => backend.Ping() as Promise<PingResult>,
  chooseROMRoot: () => backend.ChooseROMRoot(),
  getLibraryState: () => backend.GetLibraryState() as Promise<State>,
  setROMRoot: (root: string) => backend.SetROMRoot(root),
  startScan: (root: string) => backend.StartScan(root) as Promise<Task>,
  startScrape: (opts: ScrapeOptions) =>
    backend.StartScrape(opts as ServiceModels.ScrapeOptions) as Promise<Task>,
  startApply: (opts: ApplyOptions) =>
    backend.StartApply(opts as ServiceModels.ApplyOptions) as Promise<Task>,
  cancelTask: (id: number) => backend.CancelTask(id) as Promise<Task>,
  listSystems: () => backend.ListSystems() as Promise<SystemRecord[]>,
  listROMs: (filter: ROMFilter) =>
    backend.ListROMs(filter as StoreModels.ROMFilter) as Promise<ROMListResult>,
  getROMDetail: (id: number) => backend.GetROMDetail(id) as Promise<ROMDetail>,
  resolveMatch: (romId: number, candidateGameId: string) =>
    backend.ResolveMatch(romId, candidateGameId) as Promise<ROM>,
  rejectMatch: (romId: number) => backend.RejectMatch(romId) as Promise<ROM>,
  getHealth: () => backend.GetHealth() as Promise<HealthReport>,
  getApplyLog: (limit: number) => backend.GetApplyLog(limit) as Promise<ApplyLogEntry[]>,
  listTasks: (limit: number) => backend.ListTasks(limit) as Promise<Task[]>,
};

export type Api = typeof api;

import type {
  AppInfo,
  ApplyLogEntry,
  HealthReport,
  PingResult,
  ProviderInfo,
  ROM,
  ROMDetail,
  State,
  Task,
} from '../lib/api';

export function makeAppInfo(overrides: Partial<AppInfo> = {}): AppInfo {
  return {
    name: 'LightScraper',
    version: '0.1.0',
    commit: 'abc1234',
    buildDate: '2026-12-18T00:00:00Z',
    ...overrides,
  };
}

export function makePing(overrides: Partial<PingResult> = {}): PingResult {
  return {
    status: 'ok',
    message: 'Backend connected',
    database: 'ready',
    schemaVersion: 2,
    goVersion: 'go1.27.1',
    ...overrides,
  };
}

export function makeProvider(overrides: Partial<ProviderInfo> = {}): ProviderInfo {
  return {
    id: 'screenscraper',
    name: 'ScreenScraper',
    configured: true,
    requiresCredentials: true,
    message: 'Credentials loaded from environment.',
    ...overrides,
  };
}

export function makeTask(overrides: Partial<Task> = {}): Task {
  return {
    id: 1,
    type: 'scan',
    state: 'succeeded',
    progressDone: 1,
    progressTotal: 1,
    message: 'Done',
    createdAt: '2026-12-18T10:00:00Z',
    updatedAt: '2026-12-18T10:00:00Z',
    ...overrides,
  };
}

export function makeROM(overrides: Partial<ROM> = {}): ROM {
  return {
    id: 1,
    systemId: 'nes',
    relativePath: 'DemoQuest (USA).nes',
    name: 'DemoQuest (USA).nes',
    extension: '.nes',
    sizeBytes: 2048,
    modTime: '2026-12-18T10:00:00Z',
    displayName: 'DemoQuest (USA)',
    present: true,
    metadata: {
      ProviderID: 'mock',
      ProviderGameID: '1',
      Name: 'DemoQuest',
      SortName: '',
      Description: 'A demo adventure.',
      Rating: '0.8',
      ReleaseDate: '1990-05-01',
      Developer: 'Demo Studio',
      Publisher: 'Demo Publishing',
      Genre: 'Adventure',
      Players: '1',
      Family: '',
      Region: 'usa',
      Tags: '',
      Language: '',
      Emulator: '',
      Core: '',
      Media: {},
    },
    matchStatus: 'auto',
    matchScore: 0.98,
    matchReason: 'exact_title',
    providerId: 'mock',
    providerGameId: '1',
    scrapedAt: '2026-12-18T10:01:00Z',
    updatedAt: '2026-12-18T10:01:00Z',
    ...overrides,
  };
}

export function makeDetail(rom: ROM, overrides: Partial<ROMDetail> = {}): ROMDetail {
  return {
    rom,
    mediaAssets: [],
    inGamelist: false,
    gamelistNote: 'no gamelist.xml',
    ...overrides,
  };
}

export function makeState(overrides: Partial<State> = {}): State {
  return {
    romRoot: '/roms',
    systems: [
      {
        id: 'nes',
        path: '/roms/nes',
        extensions: ['.nes', '.zip'],
        romCount: 2,
        present: true,
        scannedAt: '2026-12-18T10:00:00Z',
      },
      {
        id: 'snes',
        path: '/roms/snes',
        extensions: ['.sfc'],
        romCount: 1,
        present: true,
        scannedAt: '2026-12-18T10:00:00Z',
      },
    ],
    providers: [makeProvider()],
    latestTasks: [],
    ...overrides,
  };
}

export function makeHealthReport(overrides: Partial<HealthReport> = {}): HealthReport {
  return {
    generatedAt: '2026-12-18T10:00:00Z',
    systems: 2,
    roms: 3,
    totalIssues: 2,
    truncated: false,
    counts: { error: 0, warning: 1, info: 1 },
    issues: [
      {
        code: 'match_ambiguous',
        severity: 'warning',
        systemId: 'nes',
        romId: 2,
        relativePath: 'Twin Quest (USA).nes',
        message: 'Match needs review before it can be applied.',
      },
      {
        code: 'metadata_missing',
        severity: 'info',
        systemId: 'snes',
        romId: 3,
        relativePath: 'DemoQuest II.sfc',
        message: 'No matched metadata yet.',
      },
    ],
    ...overrides,
  };
}

export function makeApplyLogEntry(overrides: Partial<ApplyLogEntry> = {}): ApplyLogEntry {
  return {
    id: 1,
    systemId: 'nes',
    romId: 1,
    relativePath: 'DemoQuest (USA).nes',
    field: 'name',
    action: 'add',
    newValue: 'DemoQuest',
    backupPath: '/roms/nes/gamelist.xml.bak.123',
    appliedAt: '2026-12-18T10:05:00Z',
    ...overrides,
  };
}

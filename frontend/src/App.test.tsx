import { act, render, screen, waitFor } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { beforeEach, describe, expect, it, vi } from 'vitest';
import App from './App';
import {
  makeAppInfo,
  makeApplyLogEntry,
  makeDetail,
  makeHealthReport,
  makePing,
  makeProvider,
  makeROM,
  makeState,
  makeTask,
} from './test/fixtures';

const mockApi = vi.hoisted(() => ({
  getAppInfo: vi.fn(),
  ping: vi.fn(),
  chooseROMRoot: vi.fn(),
  getLibraryState: vi.fn(),
  setROMRoot: vi.fn(),
  startScan: vi.fn(),
  startScrape: vi.fn(),
  startApply: vi.fn(),
  cancelTask: vi.fn(),
  listSystems: vi.fn(),
  listROMs: vi.fn(),
  getROMDetail: vi.fn(),
  resolveMatch: vi.fn(),
  rejectMatch: vi.fn(),
  getHealth: vi.fn(),
  getApplyLog: vi.fn(),
  listTasks: vi.fn(),
}));

const runtimeMock = vi.hoisted(() => ({
  listeners: new Map<string, (payload: unknown) => void>(),
  unsubscribe: vi.fn(),
}));

vi.mock('./lib/api', () => ({ api: mockApi }));
vi.mock('../wailsjs/runtime/runtime', () => ({
  EventsOn: vi.fn((event: string, callback: (payload: unknown) => void) => {
    runtimeMock.listeners.set(event, callback);
    return runtimeMock.unsubscribe;
  }),
}));

function setupDefaults() {
  mockApi.getAppInfo.mockResolvedValue(makeAppInfo());
  mockApi.ping.mockResolvedValue(makePing());
  mockApi.getLibraryState.mockResolvedValue(
    makeState({
      providers: [
        makeProvider(),
        makeProvider({
          id: 'other',
          name: 'Other',
          configured: false,
          requiresCredentials: false,
          message: 'Credentials are missing.',
        }),
      ],
    }),
  );
  mockApi.listROMs.mockResolvedValue({ roms: [makeROM()], total: 1 });
  mockApi.getROMDetail.mockResolvedValue(makeDetail(makeROM()));
  mockApi.startScan.mockResolvedValue(makeTask({ id: 10, type: 'scan', state: 'queued' }));
  mockApi.startScrape.mockResolvedValue(makeTask({ id: 11, type: 'scrape', state: 'running' }));
  mockApi.startApply.mockResolvedValue(makeTask({ id: 12, type: 'apply', state: 'queued' }));
  mockApi.cancelTask.mockResolvedValue(makeTask({ id: 11, type: 'scrape', state: 'cancelled' }));
  mockApi.getHealth.mockResolvedValue(makeHealthReport());
  mockApi.getApplyLog.mockResolvedValue([makeApplyLogEntry()]);
  mockApi.listTasks.mockResolvedValue([makeTask({ id: 11, type: 'scrape', state: 'running' })]);
  mockApi.chooseROMRoot.mockResolvedValue('/new/roms');
}

describe('App shell', () => {
  beforeEach(() => {
    vi.clearAllMocks();
    runtimeMock.listeners.clear();
    setupDefaults();
  });

  it('loads the library, connects the backend and shows systems and ROMs', async () => {
    render(<App />);
    expect(await screen.findByText('Backend connected')).toBeInTheDocument();
    expect(await screen.findByRole('heading', { name: 'LightScraper' })).toBeInTheDocument();
    expect(await screen.findByRole('button', { name: /^nes/ })).toBeInTheDocument();
    expect(await screen.findByText('DemoQuest (USA)')).toBeInTheDocument();
    expect(mockApi.getAppInfo).toHaveBeenCalled();
    expect(mockApi.ping).toHaveBeenCalled();
    expect(mockApi.getLibraryState).toHaveBeenCalled();
    expect(mockApi.listROMs).toHaveBeenCalledWith(
      expect.objectContaining({ systemId: 'nes', includeMissing: false }),
    );
  });

  it('starts a scan, displays the active task and refreshes after a task event', async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByText('DemoQuest (USA)');

    mockApi.getLibraryState.mockResolvedValue(
      makeState({ latestTasks: [makeTask({ id: 10, type: 'scan', state: 'queued' })] }),
    );

    await user.click(screen.getByRole('button', { name: 'Scan library' }));
    expect(mockApi.startScan).toHaveBeenCalledWith('/roms');
    expect(await screen.findByText('Library scan')).toBeInTheDocument();
    expect(await screen.findByRole('button', { name: 'Cancel' })).toBeInTheDocument();

    const callsBefore = mockApi.getLibraryState.mock.calls.length;
    await act(async () => {
      runtimeMock.listeners.get('library:task')?.(
        makeTask({ id: 10, type: 'scan', state: 'running', progressDone: 1, progressTotal: 2 }),
      );
    });
    await waitFor(() => {
      expect(screen.getByText(/1\/2/)).toBeInTheDocument();
    });

    await act(async () => {
      runtimeMock.listeners.get('library:task')?.(
        makeTask({ id: 10, type: 'scan', state: 'succeeded', progressDone: 2, progressTotal: 2 }),
      );
    });
    await waitFor(() => {
      expect(mockApi.getLibraryState.mock.calls.length).toBeGreaterThan(callsBefore);
    });
  });

  it('cancels a running task from the header', async () => {
    const user = userEvent.setup();
    mockApi.getLibraryState.mockResolvedValue(
      makeState({
        latestTasks: [
          makeTask({ id: 11, type: 'scrape', state: 'running', progressTotal: 2, progressDone: 1 }),
        ],
      }),
    );
    render(<App />);
    const cancel = await screen.findByRole('button', { name: 'Cancel' });
    await user.click(cancel);
    expect(mockApi.cancelTask).toHaveBeenCalledWith(11);
  });

  it('navigates to activity, health and settings views', async () => {
    const user = userEvent.setup();
    render(<App />);
    await screen.findByText('DemoQuest (USA)');

    await user.click(screen.getByRole('button', { name: /Activity/ }));
    expect(await screen.findByRole('heading', { name: 'Tasks & audit trail' })).toBeInTheDocument();
    expect(await screen.findByText('DemoQuest (USA).nes')).toBeInTheDocument();

    await user.click(screen.getByRole('button', { name: /Health/ }));
    expect(
      await screen.findByText('Match needs review before it can be applied.'),
    ).toBeInTheDocument();
    expect(screen.getByText('All issues').parentElement).toHaveTextContent('2');

    await user.click(screen.getByRole('button', { name: /Settings/ }));
    expect(await screen.findByText('LIGHTSCRAPER_SCREENSCRAPER_DEV_PASSWORD')).toBeInTheDocument();
    expect(screen.getByText('Configured')).toBeInTheDocument();
    expect(screen.getByText('Not configured')).toBeInTheDocument();
    expect(screen.getByText(/never stored/)).toBeInTheDocument();
  });

  it('subscribes to events and unsubscribes on unmount', async () => {
    const view = render(<App />);
    await screen.findByText('DemoQuest (USA)');
    expect(runtimeMock.listeners.has('library:task')).toBe(true);
    expect(runtimeMock.listeners.has('backend:heartbeat')).toBe(true);
    view.unmount();
    expect(runtimeMock.unsubscribe).toHaveBeenCalledTimes(2);
  });

  it('shows a backend error when ping fails', async () => {
    mockApi.ping.mockRejectedValue(new Error('database unavailable'));
    render(<App />);
    expect(await screen.findByRole('alert')).toHaveTextContent('database unavailable');
    expect(screen.getByText('Backend unavailable')).toBeInTheDocument();
  });
});

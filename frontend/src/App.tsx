import { useCallback, useEffect, useMemo, useRef, useState } from 'react';
import { EventsOn } from '../wailsjs/runtime/runtime';
import { api, type AppInfo, type PingResult, type State, type Task } from './lib/api';
import { describeError, isActiveTask, taskStateLabel, taskTypeLabel } from './lib/format';
import ActivityView from './components/ActivityView';
import HealthView from './components/HealthView';
import LibraryView from './components/LibraryView';
import ReviewView from './components/ReviewView';
import SettingsView from './components/SettingsView';
import './App.css';

const TASK_EVENT = 'library:task';
const HEARTBEAT_EVENT = 'backend:heartbeat';

type TabId = 'library' | 'review' | 'health' | 'activity' | 'settings';
type ConnectionState = 'connecting' | 'connected' | 'error';

interface Heartbeat {
  Sequence?: number;
  sequence?: number;
  Version?: string;
  version?: string;
}

const TABS: Array<{ id: TabId; label: string; hint: string }> = [
  { id: 'library', label: 'Library', hint: 'Scan, scrape and apply' },
  { id: 'review', label: 'Review', hint: 'Resolve uncertain matches' },
  { id: 'health', label: 'Health', hint: 'Find library problems' },
  { id: 'activity', label: 'Activity', hint: 'Tasks and audit log' },
  { id: 'settings', label: 'Settings', hint: 'Provider and privacy' },
];

function emptyState(): State {
  return {
    romRoot: '',
    systems: [],
    providers: [],
    latestTasks: [],
  };
}

function upsertTask(list: Task[], task: Task): Task[] {
  const filtered = list.filter((item) => item.id !== task.id);
  return [task, ...filtered].slice(0, 20);
}

function App() {
  const [info, setInfo] = useState<AppInfo | null>(null);
  const [ping, setPing] = useState<PingResult | null>(null);
  const [state, setState] = useState<State>(() => emptyState());
  const [connection, setConnection] = useState<ConnectionState>('connecting');
  const [globalError, setGlobalError] = useState<string | null>(null);
  const [tab, setTab] = useState<TabId>('library');
  const [heartbeat, setHeartbeat] = useState<{ sequence: number; version: string } | null>(null);
  const [refreshKey, setRefreshKey] = useState(0);
  const [cancelling, setCancelling] = useState(false);
  const mounted = useRef(true);

  const refreshState = useCallback(async () => {
    try {
      const next = await api.getLibraryState();
      if (mounted.current) {
        setState(next);
      }
    } catch (cause) {
      if (mounted.current) {
        setGlobalError(describeError(cause));
      }
    }
  }, []);

  const checkBackend = useCallback(async () => {
    setConnection('connecting');
    setGlobalError(null);
    try {
      const [nextInfo, nextPing] = await Promise.all([api.getAppInfo(), api.ping()]);
      if (!mounted.current) {
        return;
      }
      setInfo(nextInfo);
      setPing(nextPing);
      setConnection('connected');
      await refreshState();
    } catch (cause) {
      if (!mounted.current) {
        return;
      }
      setConnection('error');
      setPing(null);
      setGlobalError(describeError(cause));
    }
  }, [refreshState]);

  useEffect(() => {
    mounted.current = true;

    const unsubscribeTasks = EventsOn(TASK_EVENT, (payload: unknown) => {
      if (typeof payload !== 'object' || payload === null) {
        return;
      }
      const task = payload as Task;
      if (typeof task.id !== 'number' || typeof task.type !== 'string') {
        return;
      }
      setState((current) => ({
        ...current,
        latestTasks: upsertTask(current.latestTasks ?? [], task),
      }));
      if (
        !isActiveTask(task.state) &&
        (task.state === 'succeeded' || task.state === 'failed' || task.state === 'cancelled')
      ) {
        setRefreshKey((value) => value + 1);
        void refreshState();
      }
    });

    const unsubscribeHeartbeat = EventsOn(HEARTBEAT_EVENT, (payload: unknown) => {
      if (typeof payload !== 'object' || payload === null) {
        return;
      }
      const beat = payload as Heartbeat;
      const sequence = beat.Sequence ?? beat.sequence ?? 0;
      const version = beat.Version ?? beat.version ?? '';
      setHeartbeat({ sequence, version });
    });

    void checkBackend();

    return () => {
      mounted.current = false;
      unsubscribeTasks();
      unsubscribeHeartbeat();
    };
  }, [checkBackend, refreshState]);

  const activeTask = useMemo(
    () => (state.latestTasks ?? []).find((task) => isActiveTask(task.state)) ?? null,
    [state.latestTasks],
  );

  const handleTaskStarted = useCallback((task: Task) => {
    setState((current) => ({
      ...current,
      latestTasks: upsertTask(current.latestTasks ?? [], task),
    }));
  }, []);

  const handleCancelActive = useCallback(async () => {
    if (!activeTask) {
      return;
    }
    setCancelling(true);
    try {
      const updated = await api.cancelTask(activeTask.id);
      setState((current) => ({
        ...current,
        latestTasks: upsertTask(current.latestTasks ?? [], updated),
      }));
    } catch (cause) {
      setGlobalError(describeError(cause));
    } finally {
      setCancelling(false);
    }
  }, [activeTask]);

  const handleLibraryChanged = useCallback(async () => {
    setRefreshKey((value) => value + 1);
    await refreshState();
  }, [refreshState]);

  const statusLabel =
    connection === 'connected'
      ? 'Backend connected'
      : connection === 'error'
        ? 'Backend unavailable'
        : 'Connecting';

  const activeTab = TABS.find((item) => item.id === tab) ?? TABS[0];
  const progressPercent =
    activeTask && activeTask.progressTotal > 0
      ? Math.min(100, Math.round((activeTask.progressDone / activeTask.progressTotal) * 100))
      : 0;

  return (
    <div className="app-shell">
      <aside className="sidebar">
        <div className="brand">
          <span className="brand-mark" aria-hidden="true">
            LS
          </span>
          <div>
            <p className="eyebrow">Local-first retro library</p>
            <h1>LightScraper</h1>
          </div>
        </div>
        <nav className="nav" aria-label="Main navigation">
          {TABS.map((item) => (
            <button
              key={item.id}
              type="button"
              className={`nav-item ${tab === item.id ? 'active' : ''}`}
              onClick={() => setTab(item.id)}
              aria-current={tab === item.id ? 'page' : undefined}
            >
              <span>{item.label}</span>
              <span className="nav-hint">{item.hint}</span>
            </button>
          ))}
        </nav>
        <div className="sidebar-footer">
          <div className={`status status-${connection}`} role="status" aria-live="polite">
            <span className="status-dot" aria-hidden="true" />
            {statusLabel}
          </div>
          <p className="muted tiny">
            v{info?.version ?? '0.1.0-dev'} · schema {ping ? `v${ping.schemaVersion}` : '—'}
          </p>
          <button
            type="button"
            className="button ghost small"
            onClick={() => void checkBackend()}
            disabled={connection === 'connecting'}
          >
            Recheck backend
          </button>
        </div>
      </aside>

      <div className="workspace">
        <header className="topbar">
          <div>
            <p className="eyebrow">{activeTab.hint}</p>
            <h2>{activeTab.label}</h2>
          </div>
          {activeTask ? (
            <div className="active-task" role="status" aria-live="polite">
              <div className="active-task-text">
                <strong>{taskTypeLabel(activeTask.type)}</strong>
                <span className="muted small">
                  {' '}
                  {taskStateLabel(activeTask.state)}
                  {activeTask.progressTotal > 0
                    ? ` · ${activeTask.progressDone}/${activeTask.progressTotal}`
                    : ''}
                  {activeTask.message ? ` · ${activeTask.message}` : ''}
                </span>
              </div>
              <div className="progress-track compact">
                <div className="progress-fill" style={{ width: `${progressPercent}%` }} />
              </div>
              {activeTask.state === 'running' || activeTask.state === 'queued' ? (
                <button
                  type="button"
                  className="button danger small"
                  onClick={() => void handleCancelActive()}
                  disabled={cancelling}
                >
                  {cancelling ? 'Cancelling…' : 'Cancel'}
                </button>
              ) : null}
            </div>
          ) : null}
        </header>

        {globalError ? (
          <div className="alert error" role="alert">
            <strong>Backend error.</strong> {globalError}
          </div>
        ) : null}

        <main className="content">
          {tab === 'library' ? (
            <LibraryView
              state={state}
              activeTask={activeTask}
              refreshKey={refreshKey}
              onStateChanged={refreshState}
              onTaskStarted={handleTaskStarted}
            />
          ) : null}
          {tab === 'review' ? (
            <ReviewView refreshKey={refreshKey} onLibraryChanged={handleLibraryChanged} />
          ) : null}
          {tab === 'health' ? <HealthView refreshKey={refreshKey} /> : null}
          {tab === 'activity' ? (
            <ActivityView refreshKey={refreshKey} onLibraryChanged={handleLibraryChanged} />
          ) : null}
          {tab === 'settings' ? (
            <SettingsView
              info={info}
              ping={ping}
              providers={state.providers ?? []}
              heartbeat={heartbeat}
              connection={connection}
            />
          ) : null}
        </main>
      </div>
    </div>
  );
}

export default App;

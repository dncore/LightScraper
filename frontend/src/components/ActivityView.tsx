import { useCallback, useEffect, useState } from 'react';
import { api, type ApplyLogEntry, type Task } from '../lib/api';
import {
  describeError,
  formatTimestamp,
  isActiveTask,
  taskStateLabel,
  taskTypeLabel,
} from '../lib/format';

interface ActivityViewProps {
  refreshKey: number;
  onLibraryChanged: () => void | Promise<void>;
}

export default function ActivityView({ refreshKey, onLibraryChanged }: ActivityViewProps) {
  const [taskList, setTaskList] = useState<Task[]>([]);
  const [logEntries, setLogEntries] = useState<ApplyLogEntry[]>([]);
  const [error, setError] = useState<string | null>(null);
  const [cancellingId, setCancellingId] = useState<number | null>(null);
  const [localVersion, setLocalVersion] = useState(0);

  const load = useCallback(async () => {
    setError(null);
    try {
      const [nextTasks, nextLog] = await Promise.all([api.listTasks(20), api.getApplyLog(30)]);
      setTaskList(nextTasks ?? []);
      setLogEntries(nextLog ?? []);
    } catch (cause) {
      setError(describeError(cause));
    }
  }, []);

  useEffect(() => {
    void load();
  }, [load, refreshKey, localVersion]);

  const handleCancel = useCallback(
    async (id: number) => {
      setError(null);
      setCancellingId(id);
      try {
        await api.cancelTask(id);
        setLocalVersion((value) => value + 1);
        await onLibraryChanged();
      } catch (cause) {
        setError(describeError(cause));
      } finally {
        setCancellingId(null);
      }
    },
    [onLibraryChanged],
  );

  return (
    <div className="view activity-view">
      <section className="panel">
        <div className="panel-heading">
          <div>
            <p className="eyebrow">Activity</p>
            <h2>Tasks &amp; audit trail</h2>
          </div>
          <button type="button" className="button secondary" onClick={() => void load()}>
            Refresh
          </button>
        </div>
        <p className="hint">
          Tasks are persisted in SQLite. Closing the window preserves completed work; an interrupted
          task resumes on the next start.
        </p>
      </section>

      {error ? (
        <div className="alert error" role="alert">
          {error}
        </div>
      ) : null}

      <section className="panel">
        <h3>Recent tasks</h3>
        {taskList.length === 0 ? (
          <p className="muted empty-inline">No tasks yet.</p>
        ) : (
          <div className="task-list">
            {taskList.map((task) => {
              const total = task.progressTotal || 0;
              const done = Math.min(task.progressDone || 0, total || task.progressDone || 0);
              const ratio =
                total > 0 ? Math.round((done / total) * 100) : task.state === 'succeeded' ? 100 : 0;
              return (
                <article key={task.id} className={`task-card state-${task.state}`}>
                  <div className="task-card-head">
                    <div>
                      <strong>{taskTypeLabel(task.type)}</strong>
                      <span className="muted tiny"> #{task.id}</span>
                    </div>
                    <span className={`status-pill tone-${taskTone(task.state)}`}>
                      {taskStateLabel(task.state)}
                    </span>
                  </div>
                  <div
                    className="progress-track"
                    aria-label={`${taskTypeLabel(task.type)} progress`}
                  >
                    <div className="progress-fill" style={{ width: `${ratio}%` }} />
                  </div>
                  <div className="task-meta muted tiny">
                    {total > 0 ? `${done} / ${total}` : task.state === 'succeeded' ? 'Done' : '—'}
                    {task.message ? ` · ${task.message}` : ''}
                    {task.createdAt
                      ? ` · started ${formatTimestamp(task.startedAt || task.createdAt)}`
                      : ''}
                  </div>
                  {task.error ? <p className="text-danger tiny">{task.error}</p> : null}
                  {isActiveTask(task.state) ? (
                    <div className="actions-row">
                      <button
                        type="button"
                        className="button danger small"
                        disabled={cancellingId === task.id}
                        onClick={() => void handleCancel(task.id)}
                      >
                        {cancellingId === task.id ? 'Cancelling…' : 'Cancel task'}
                      </button>
                    </div>
                  ) : null}
                </article>
              );
            })}
          </div>
        )}
      </section>

      <section className="panel">
        <h3>Gamelist apply log</h3>
        {logEntries.length === 0 ? (
          <p className="muted empty-inline">No gamelist changes applied yet.</p>
        ) : (
          <div className="table-wrap">
            <table className="data-table">
              <thead>
                <tr>
                  <th>Applied</th>
                  <th>System</th>
                  <th>ROM</th>
                  <th>Field</th>
                  <th>Action</th>
                  <th>New value</th>
                  <th>Backup</th>
                </tr>
              </thead>
              <tbody>
                {logEntries.map((entry) => (
                  <tr key={entry.id}>
                    <td>{formatTimestamp(entry.appliedAt)}</td>
                    <td>{entry.systemId}</td>
                    <td>{entry.relativePath}</td>
                    <td>
                      <code>{entry.field}</code>
                    </td>
                    <td>{entry.action}</td>
                    <td className="cell-truncate">{entry.newValue || entry.oldValue || '—'}</td>
                    <td className="cell-truncate">
                      {entry.backupPath ? entry.backupPath.split(/[\\/]/).pop() : '—'}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </section>
    </div>
  );
}

function taskTone(state: string): 'ok' | 'warn' | 'bad' | 'muted' {
  switch (state) {
    case 'succeeded':
      return 'ok';
    case 'running':
    case 'queued':
      return 'warn';
    case 'failed':
      return 'bad';
    default:
      return 'muted';
  }
}

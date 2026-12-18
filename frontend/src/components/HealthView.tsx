import { useCallback, useEffect, useMemo, useState } from 'react';
import { api, type HealthReport } from '../lib/api';
import { describeError, formatTimestamp } from '../lib/format';

interface HealthViewProps {
  refreshKey: number;
}

const SEVERITIES = ['error', 'warning', 'info'] as const;

export default function HealthView({ refreshKey }: HealthViewProps) {
  const [report, setReport] = useState<HealthReport | null>(null);
  const [loading, setLoading] = useState(false);
  const [error, setError] = useState<string | null>(null);
  const [severityFilter, setSeverityFilter] = useState<string>('all');
  const [localVersion, setLocalVersion] = useState(0);

  const load = useCallback(() => {
    setLoading(true);
    setError(null);
    api
      .getHealth()
      .then((next) => setReport(next))
      .catch((cause) => setError(describeError(cause)))
      .finally(() => setLoading(false));
  }, []);

  useEffect(() => {
    load();
  }, [load, refreshKey, localVersion]);

  const issues = useMemo(() => {
    if (!report) {
      return [];
    }
    return severityFilter === 'all'
      ? report.issues
      : report.issues.filter((issue) => issue.severity === severityFilter);
  }, [report, severityFilter]);

  return (
    <div className="view health-view">
      <section className="panel">
        <div className="panel-heading">
          <div>
            <p className="eyebrow">Library health</p>
            <h2>Actionable issues</h2>
          </div>
          <button
            type="button"
            className="button secondary"
            onClick={() => load()}
            disabled={loading}
          >
            {loading ? 'Checking…' : 'Refresh report'}
          </button>
        </div>
        <p className="hint">
          Health checks run read-only against the local library and gamelist files. They never
          modify ROMs or media.
        </p>
      </section>

      {error ? (
        <div className="alert error" role="alert">
          {error}
        </div>
      ) : null}

      {report ? (
        <>
          <div className="stat-cards">
            <button
              type="button"
              className={`stat-card ${severityFilter === 'all' ? 'active' : ''}`}
              onClick={() => setSeverityFilter('all')}
            >
              <span className="stat-label">All issues</span>
              <span className="stat-value">{report.totalIssues}</span>
            </button>
            {SEVERITIES.map((severity) => (
              <button
                key={severity}
                type="button"
                className={`stat-card severity-${severity} ${severityFilter === severity ? 'active' : ''}`}
                onClick={() => setSeverityFilter(severity)}
              >
                <span className="stat-label">{severity}</span>
                <span className="stat-value">{report.counts?.[severity] ?? 0}</span>
              </button>
            ))}
          </div>

          <section className="panel">
            <div className="panel-heading">
              <div>
                <h3>Findings</h3>
                <p className="muted tiny">
                  {report.systems} systems · {report.roms} ROMs · generated{' '}
                  {formatTimestamp(report.generatedAt)}
                </p>
              </div>
              {report.truncated ? (
                <span className="status-pill tone-warn">Showing first {report.issues.length}</span>
              ) : null}
            </div>
            {issues.length === 0 ? (
              <p className="muted empty-inline">No issues in this category.</p>
            ) : (
              <div className="table-wrap">
                <table className="data-table">
                  <thead>
                    <tr>
                      <th>Severity</th>
                      <th>Code</th>
                      <th>System / ROM</th>
                      <th>Message</th>
                    </tr>
                  </thead>
                  <tbody>
                    {issues.map((issue, index) => (
                      <tr key={`${issue.code}-${issue.systemId}-${issue.relativePath}-${index}`}>
                        <td>
                          <span className={`status-pill tone-${severityTone(issue.severity)}`}>
                            {issue.severity}
                          </span>
                        </td>
                        <td>
                          <code>{issue.code}</code>
                        </td>
                        <td>
                          {issue.systemId || '—'}
                          {issue.relativePath ? (
                            <div className="muted tiny">{issue.relativePath}</div>
                          ) : null}
                        </td>
                        <td>{issue.message}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </section>
        </>
      ) : loading ? (
        <p className="muted">Analyzing library…</p>
      ) : null}
    </div>
  );
}

function severityTone(severity: string): 'bad' | 'warn' | 'muted' {
  if (severity === 'error') {
    return 'bad';
  }
  if (severity === 'warning') {
    return 'warn';
  }
  return 'muted';
}

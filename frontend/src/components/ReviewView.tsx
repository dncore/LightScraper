import { useCallback, useEffect, useState } from 'react';
import { api, type ROM, type ROMDetail } from '../lib/api';
import {
  describeError,
  formatBytes,
  matchStatusLabel,
  matchStatusTone,
  percent,
} from '../lib/format';

interface ReviewViewProps {
  refreshKey: number;
  onLibraryChanged: () => void | Promise<void>;
}

export default function ReviewView({ refreshKey, onLibraryChanged }: ReviewViewProps) {
  const [statusFilter, setStatusFilter] = useState('ambiguous');
  const [roms, setRoms] = useState<ROM[]>([]);
  const [loading, setLoading] = useState(false);
  const [listError, setListError] = useState<string | null>(null);
  const [selectedRomId, setSelectedRomId] = useState<number | null>(null);
  const [detail, setDetail] = useState<ROMDetail | null>(null);
  const [detailLoading, setDetailLoading] = useState(false);
  const [detailError, setDetailError] = useState<string | null>(null);
  const [actionError, setActionError] = useState<string | null>(null);
  const [busyAction, setBusyAction] = useState<string | null>(null);
  const [localVersion, setLocalVersion] = useState(0);

  useEffect(() => {
    let cancelled = false;
    setLoading(true);
    setListError(null);
    api
      .listROMs({
        systemId: '',
        search: '',
        matchStatus: statusFilter,
        includeMissing: false,
        limit: 200,
        offset: 0,
      })
      .then((result) => {
        if (cancelled) {
          return;
        }
        setRoms(result.roms ?? []);
        setSelectedRomId((current) => {
          if (current !== null && (result.roms ?? []).some((rom) => rom.id === current)) {
            return current;
          }
          return result.roms && result.roms.length > 0 ? result.roms[0].id : null;
        });
      })
      .catch((cause) => {
        if (!cancelled) {
          setListError(describeError(cause));
        }
      })
      .finally(() => {
        if (!cancelled) {
          setLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [statusFilter, refreshKey, localVersion]);

  useEffect(() => {
    if (selectedRomId === null) {
      setDetail(null);
      return;
    }
    let cancelled = false;
    setDetailLoading(true);
    setDetailError(null);
    api
      .getROMDetail(selectedRomId)
      .then((next) => {
        if (!cancelled) {
          setDetail(next);
        }
      })
      .catch((cause) => {
        if (!cancelled) {
          setDetailError(describeError(cause));
        }
      })
      .finally(() => {
        if (!cancelled) {
          setDetailLoading(false);
        }
      });
    return () => {
      cancelled = true;
    };
  }, [selectedRomId, refreshKey, localVersion]);

  const refresh = useCallback(async () => {
    setLocalVersion((value) => value + 1);
    await onLibraryChanged();
  }, [onLibraryChanged]);

  const handleResolve = useCallback(
    async (candidateGameId: string) => {
      if (selectedRomId === null) {
        return;
      }
      setActionError(null);
      setBusyAction(candidateGameId);
      try {
        await api.resolveMatch(selectedRomId, candidateGameId);
        await refresh();
      } catch (cause) {
        setActionError(describeError(cause));
      } finally {
        setBusyAction(null);
      }
    },
    [selectedRomId, refresh],
  );

  const handleReject = useCallback(async () => {
    if (selectedRomId === null) {
      return;
    }
    setActionError(null);
    setBusyAction('reject');
    try {
      await api.rejectMatch(selectedRomId);
      await refresh();
    } catch (cause) {
      setActionError(describeError(cause));
    } finally {
      setBusyAction(null);
    }
  }, [selectedRomId, refresh]);

  return (
    <div className="view review-view">
      <section className="panel">
        <div className="panel-heading">
          <div>
            <p className="eyebrow">Review queue</p>
            <h2>Resolve uncertain matches</h2>
          </div>
          <label className="inline-field">
            <span>Queue</span>
            <select
              className="select-input"
              aria-label="Review queue filter"
              value={statusFilter}
              onChange={(event) => setStatusFilter(event.target.value)}
            >
              <option value="ambiguous">Needs review</option>
              <option value="none">No match found</option>
            </select>
          </label>
        </div>
        <p className="hint">
          Ambiguous matches are never applied automatically. Pick the correct candidate or reject
          the match; manual choices are applied with the same non-destructive gamelist policy.
        </p>
      </section>

      {actionError ? (
        <div className="alert error" role="alert">
          {actionError}
        </div>
      ) : null}

      <div className="review-grid">
        <section className="panel review-list" aria-labelledby="review-list-heading">
          <h3 id="review-list-heading">
            {statusFilter === 'ambiguous' ? 'Needs review' : 'No match found'} ({roms.length})
          </h3>
          {listError ? (
            <div className="alert error" role="alert">
              {listError}
            </div>
          ) : loading ? (
            <p className="muted">Loading queue…</p>
          ) : roms.length === 0 ? (
            <p className="muted empty-inline">
              {statusFilter === 'ambiguous'
                ? 'Nothing needs review right now.'
                : 'No ROMs without a match.'}
            </p>
          ) : (
            <ul className="review-items">
              {roms.map((rom) => (
                <li key={rom.id}>
                  <button
                    type="button"
                    className={`review-item ${selectedRomId === rom.id ? 'active' : ''}`}
                    onClick={() => setSelectedRomId(rom.id)}
                  >
                    <span className="review-item-title">{rom.displayName || rom.name}</span>
                    <span className="muted tiny">
                      {rom.systemId} · {formatBytes(rom.sizeBytes)}
                    </span>
                    <span className={`status-pill tone-${matchStatusTone(rom.matchStatus)}`}>
                      {matchStatusLabel(rom.matchStatus)}
                      {rom.matchScore > 0 ? ` · ${percent(rom.matchScore)}` : ''}
                    </span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </section>

        <section className="panel review-detail" aria-labelledby="candidates-heading">
          <h3 id="candidates-heading">Candidates</h3>
          {selectedRomId === null ? (
            <p className="muted small">Select a ROM from the queue to review candidates.</p>
          ) : detailLoading && !detail ? (
            <p className="muted small">Loading candidates…</p>
          ) : detailError ? (
            <div className="alert error" role="alert">
              {detailError}
            </div>
          ) : detail ? (
            <div className="detail-body">
              <div className="review-rom-header">
                <div>
                  <p className="detail-title">{detail.rom.displayName || detail.rom.name}</p>
                  <p className="muted tiny">{detail.rom.relativePath}</p>
                </div>
                <button
                  type="button"
                  className="button danger small"
                  onClick={() => void handleReject()}
                  disabled={busyAction !== null}
                >
                  Reject match
                </button>
              </div>
              {detail.rom.candidates && detail.rom.candidates.length > 0 ? (
                <ul className="candidate-list">
                  {detail.rom.candidates.map((scored) => {
                    const candidate = scored.Candidate;
                    return (
                      <li
                        key={`${candidate.ProviderID}-${candidate.GameID}`}
                        className="candidate-card"
                      >
                        <div className="candidate-header">
                          <div>
                            <p className="candidate-title">{candidate.Title}</p>
                            {candidate.AltTitles && candidate.AltTitles.length > 0 ? (
                              <p className="muted tiny">
                                Also known as: {candidate.AltTitles.join(', ')}
                              </p>
                            ) : null}
                          </div>
                          <span className="score-badge">{percent(scored.Score)}</span>
                        </div>
                        <dl className="kv compact">
                          <div>
                            <dt>Regions</dt>
                            <dd>{(candidate.Regions || []).join(', ') || '—'}</dd>
                          </div>
                          <div>
                            <dt>Released</dt>
                            <dd>{candidate.ReleaseDate || '—'}</dd>
                          </div>
                          <div>
                            <dt>Developer</dt>
                            <dd>{candidate.Developer || '—'}</dd>
                          </div>
                          <div>
                            <dt>Publisher</dt>
                            <dd>{candidate.Publisher || '—'}</dd>
                          </div>
                          <div>
                            <dt>Genre</dt>
                            <dd>{candidate.Genre || '—'}</dd>
                          </div>
                        </dl>
                        {candidate.Description ? (
                          <p className="candidate-desc">{candidate.Description}</p>
                        ) : null}
                        <div className="actions-row">
                          <button
                            type="button"
                            className="button primary small"
                            onClick={() => void handleResolve(candidate.GameID)}
                            disabled={busyAction !== null}
                          >
                            {busyAction === candidate.GameID ? 'Applying…' : 'Use this match'}
                          </button>
                        </div>
                      </li>
                    );
                  })}
                </ul>
              ) : (
                <p className="muted">
                  This ROM has no stored candidates. Run a new scrape or check the provider
                  configuration.
                </p>
              )}
            </div>
          ) : null}
        </section>
      </div>
    </div>
  );
}
